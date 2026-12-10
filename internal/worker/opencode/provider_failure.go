package opencode

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ProviderFailure is what the model provider answered a failed request, as
// OpenCode reported it: the HTTP status (0 when OpenCode named none) and
// OpenCode's error type (2.x error.type, 1.x error.name; "" when it does
// not match ProviderErrorRule). The provider's message, the response body,
// the URL and every host name are never kept.
type ProviderFailure struct {
	Status int    `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// providerErrorRule is the shape of an error type kept from an event
// ("provider.internal", "APIError"); anything else is dropped.
var providerErrorRule = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)

// ValidProviderError reports whether s may be recorded as a provider error
// type.
func ValidProviderError(s string) bool { return providerErrorRule.MatchString(s) }

// ValidProviderStatus reports whether n may be recorded as the provider's
// HTTP status.
func ValidProviderStatus(n int) bool { return n >= 100 && n <= 599 }

// ProviderReason reports whether reason is one a call ends with because of
// what the provider answered: only such a call carries a ProviderFailure.
func ProviderReason(reason string) bool {
	switch reason {
	case "model_unavailable", "model_rate_limited", ReasonAuthFailed, ReasonModelNotFound:
		return true
	}
	return false
}

// eventFailure reads the provider failure of an error or retry event (both
// shapes, docs/REVIEW.md#공급자가-계속-실패할-때); nil when the line is neither or names
// neither a status nor a type.
func eventFailure(line []byte) *ProviderFailure {
	var event struct {
		Type  string `json:"type"`
		Error struct {
			Name string `json:"name"`
			Data struct {
				StatusCode int `json:"statusCode"`
			} `json:"data"`
			Type   string `json:"type"`
			Status int    `json:"status"`
		} `json:"error"`
	}
	if json.Unmarshal(line, &event) != nil || (event.Type != "error" && event.Type != retryEvent) {
		return nil
	}
	f := ProviderFailure{Status: cmp.Or(event.Error.Data.StatusCode, event.Error.Status), Error: cmp.Or(event.Error.Type, event.Error.Name)}
	if !ValidProviderStatus(f.Status) {
		f.Status = 0
	}
	if !ValidProviderError(f.Error) {
		f.Error = ""
	}
	if f == (ProviderFailure{}) {
		return nil
	}
	return &f
}

// errProviderFailing is the cause a call is cancelled with when OpenCode's
// retry notices show the provider keeps failing (retryWatch).
var errProviderFailing = errors.New("model provider keeps failing")

// The rule that ends a call whose provider request keeps failing
// (docs/REVIEW.md#공급자가-계속-실패할-때, A136). OpenCode 2.x announces every failed
// provider request it will send again with a retry event; the call is ended
// at the notice that
//   - names an authentication failure (401, 403, provider.auth) or a model
//     the provider does not serve (404, provider.no-route): at once;
//   - is at least the transientRetries-th in a row of any other failure, or
//     the rateLimitRetries-th of a rate limit (429, provider.rate-limit,
//     provider.free-limit), and comes failingFor or more after the first
//     notice of the run of notices;
//   - announces a next attempt that would leave less than answerRoom of the
//     call's time.
//
// A notice followed by any other event (the answer streaming) starts the
// count again, so a blip the next attempt survives costs nothing. The time
// bound keeps OpenCode's own short retries (2.4.5: 2 to 12 seconds apart)
// for a provider that fails a few times and then answers; a provider that
// announces a long wait (Retry-After: 120) ends at its second notice.
const (
	transientRetries = 2
	rateLimitRetries = 3
	failingFor       = 30 * time.Second
	answerRoom       = 30 * time.Second
	// retryLineLimit bounds the line a retry notice is read from (it carries
	// the provider's response body); a longer line is not read and counts as
	// progress.
	retryLineLimit = 1 << 20
)

// retryVerdict is the reason a call ends with at a retry notice that
// failure is the consecutive-th in a row, "" to let OpenCode try again.
// since is how long ago the first notice of the row came, wait how long
// until the announced next attempt (negative: not announced) and left the
// time left of the call (negative: no deadline).
func retryVerdict(f ProviderFailure, consecutive int, since, wait, left time.Duration) string {
	reason := failureReason(f)
	switch reason {
	case ReasonAuthFailed, ReasonModelNotFound:
		return reason
	case "model_rate_limited":
		if consecutive >= rateLimitRetries && since >= failingFor {
			return reason
		}
	default:
		if consecutive >= transientRetries && since >= failingFor {
			return reason
		}
	}
	if wait >= 0 && left >= 0 && wait+answerRoom > left {
		return reason
	}
	return ""
}

// failureReason is the reason code of a provider failure (the classes of
// errorEventReason).
func failureReason(f ProviderFailure) string {
	switch {
	case f.Status == 401 || f.Status == 403 || f.Error == "provider.auth" || f.Error == "ProviderAuthError":
		return ReasonAuthFailed
	case f.Status == 404 || f.Error == "provider.no-route" || f.Error == "ProviderModelNotFoundError" || f.Error == "ModelNotFoundError":
		return ReasonModelNotFound
	case f.Status == 429 || f.Error == "provider.rate-limit" || f.Error == "provider.free-limit":
		return "model_rate_limited"
	}
	return "model_unavailable"
}

// retryWatch reads a call's event stream while OpenCode runs
// (executor.Spec.OnStdout) and cancels the call with errProviderFailing
// when retryVerdict ends it. It keeps only the failure it ended on.
type retryWatch struct {
	ctx  context.Context
	stop context.CancelCauseFunc
	now  func() time.Time

	mu          sync.Mutex
	line        []byte
	overflow    bool
	consecutive int
	first       time.Time
	reason      string
	failure     ProviderFailure
}

func newRetryWatch(ctx context.Context, stop context.CancelCauseFunc) *retryWatch {
	return &retryWatch{ctx: ctx, stop: stop, now: time.Now}
}

// feed takes the next chunk of standard output.
func (w *retryWatch) feed(chunk []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for len(chunk) > 0 && w.reason == "" {
		i := bytes.IndexByte(chunk, '\n')
		part := chunk
		if i >= 0 {
			part = chunk[:i]
		}
		if !w.overflow {
			if len(w.line)+len(part) > retryLineLimit {
				w.overflow, w.line = true, w.line[:0]
			} else {
				w.line = append(w.line, part...)
			}
		}
		if i < 0 {
			return
		}
		if w.overflow {
			w.consecutive = 0
		} else {
			w.event(w.line)
		}
		w.line, w.overflow = w.line[:0], false
		chunk = chunk[i+1:]
	}
}

// event judges one complete line.
func (w *retryWatch) event(line []byte) {
	var event struct {
		Type        string `json:"type"`
		Timestamp   int64  `json:"timestamp"`
		NextRetryAt int64  `json:"nextRetryAt"`
		Error       struct {
			RetryAfterMs int64 `json:"retryAfterMs"`
		} `json:"error"`
	}
	if json.Unmarshal(line, &event) != nil {
		return
	}
	if event.Type != retryEvent {
		w.consecutive = 0
		return
	}
	now := w.now()
	// The row's length is read on OpenCode's own clock (each event's
	// timestamp) when it gives one.
	at := now
	if event.Timestamp > 0 {
		at = time.UnixMilli(event.Timestamp)
	}
	if w.consecutive == 0 {
		w.first = at
	}
	w.consecutive++
	f := eventFailure(line)
	if f == nil {
		f = &ProviderFailure{}
	}
	wait := time.Duration(-1)
	switch {
	case event.NextRetryAt > 0:
		wait = max(0, time.UnixMilli(event.NextRetryAt).Sub(now))
	case event.Error.RetryAfterMs > 0:
		wait = time.Duration(event.Error.RetryAfterMs) * time.Millisecond
	}
	left := time.Duration(-1)
	if dl, ok := w.ctx.Deadline(); ok {
		left = dl.Sub(now)
	}
	if reason := retryVerdict(*f, w.consecutive, at.Sub(w.first), wait, left); reason != "" {
		w.reason, w.failure = reason, *f
		w.stop(errProviderFailing)
	}
}

// result is the reason and failure the watch ended the call with ("" when
// it did not).
func (w *retryWatch) result() (string, ProviderFailure) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reason, w.failure
}

// The record of a provider failure of an attempt: later calls of the same
// attempt (Request.Scratch) to the same model do not call it again while it
// holds (docs/REVIEW.md#공급자가-계속-실패할-때, A136). It is a file in the attempt's
// scratch directory, so it lives exactly as long as the attempt's other
// review state and needs nothing shared between processes.
const (
	// providerHold is how long a provider that was unavailable or rate
	// limited is not called again; the first call after it tries again.
	providerHold = 10 * time.Minute
	heldPrefix   = "opencode.provider-failure-"
)

type heldFailure struct {
	Reason string `json:"reason"`
	Status int    `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
	// Until is the end of the hold (Unix seconds); 0 holds for the rest of
	// the attempt (authentication, model not found).
	Until int64 `json:"until,omitempty"`
}

func heldPath(scratch, model string) string {
	sum := sha256.Sum256([]byte(model))
	return filepath.Join(scratch, heldPrefix+hex.EncodeToString(sum[:8])+".json")
}

// holdFailure records reply's provider failure for the attempt's later
// calls of model. A failure to write leaves the later calls to find out for
// themselves.
func holdFailure(scratch, model string, reply Reply, now time.Time) {
	if !holdWorthy(reply) {
		return
	}
	h := heldFailure{Reason: reply.Reason, Status: reply.Provider.Status, Error: reply.Provider.Error}
	if reply.Reason != ReasonAuthFailed && reply.Reason != ReasonModelNotFound {
		h.Until = now.Add(providerHold).Unix()
	}
	data, err := json.Marshal(h)
	if err != nil {
		return
	}
	f, err := os.CreateTemp(scratch, heldPrefix+"*.tmp")
	if err != nil {
		return
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), heldPath(scratch, model))
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
}

// holdWorthy reports whether reply ended for a failure of the provider
// itself that later calls would meet too: authentication, a model not
// served, a rate limit, a provider that kept failing through OpenCode's
// retries, or a final 5xx. One request the provider refused (another 4xx)
// and OpenCode's own errors are the call's alone.
func holdWorthy(reply Reply) bool {
	f := reply.Provider
	if f == nil || reply.ProviderEarlier {
		return false
	}
	switch reply.Reason {
	case ReasonAuthFailed, ReasonModelNotFound, "model_rate_limited":
		return true
	case "model_unavailable":
		return reply.providerRepeated || f.Status >= 500
	}
	return false
}

// providerSide reports whether an error event's detail is the provider's
// answer: it names an HTTP status, or an error type of OpenCode's provider
// classes (2.x provider.*, 1.x API and provider errors). OpenCode's own
// errors (2.x unknown, a file not found) are not.
func providerSide(f ProviderFailure) bool {
	switch {
	case f.Status != 0, strings.HasPrefix(f.Error, "provider."):
		return true
	}
	switch f.Error {
	case "APIError", "ProviderAuthError", "ProviderModelNotFoundError", "ModelNotFoundError":
		return true
	}
	return false
}

// heldReason is the failure an earlier call of the attempt recorded for
// model and that still holds; ok false when there is none.
func heldReason(scratch, model string, now time.Time) (heldFailure, bool) {
	data, err := os.ReadFile(heldPath(scratch, model))
	if err != nil || len(data) > 4096 {
		return heldFailure{}, false
	}
	var h heldFailure
	if json.Unmarshal(data, &h) != nil || !ProviderReason(h.Reason) || (h.Until != 0 && now.Unix() >= h.Until) {
		return heldFailure{}, false
	}
	if !ValidProviderStatus(h.Status) {
		h.Status = 0
	}
	if !ValidProviderError(h.Error) {
		h.Error = ""
	}
	return h, true
}
