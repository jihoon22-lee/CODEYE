package opencode

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ProviderFailure is what the model provider answered a failed request, as
// OpenCode reported it: the HTTP status (0 when OpenCode named none) and
// OpenCode's error type (2.x error.type, 1.x error.name) when it is one of
// providerErrors, OtherProviderError for any other type and "" when OpenCode
// named none. The provider's message, the response body, the URL and every
// host name are never kept.
type ProviderFailure struct {
	Status int    `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// providerErrors are the error types a failed provider request is recorded
// with as they are: OpenCode 2.x's provider error types (2.4.5) and 1.x's
// provider error names. Every other type is recorded as OtherProviderError,
// so nothing a provider or a proxy writes reaches a record as text. The
// same list is record.ProviderErrors and the enum of the schemas, the API
// and the web client.
var providerErrors = []string{
	"APIError",
	"ModelNotFoundError",
	"ProviderAuthError",
	"ProviderModelNotFoundError",
	"provider.auth",
	"provider.budget-limit",
	"provider.chatgpt-limit",
	"provider.chatgpt-workspace-limit",
	"provider.content-filter",
	"provider.error",
	"provider.free-limit",
	"provider.go-limit",
	"provider.internal",
	"provider.invalid-output",
	"provider.invalid-request",
	"provider.model-budget-limit",
	"provider.no-route",
	"provider.quota",
	"provider.rate-limit",
	"provider.timeout",
	"provider.transport",
	"provider.unknown",
	"provider.unsupported-operation",
}

// OtherProviderError is recorded for an error type not in providerErrors.
const OtherProviderError = "other"

// ProviderErrors is the list of error types recorded as they are.
func ProviderErrors() []string { return slices.Clone(providerErrors) }

// providerErrorType is the error type kept for OpenCode's type s.
func providerErrorType(s string) string {
	switch {
	case s == "":
		return ""
	case slices.Contains(providerErrors, s):
		return s
	}
	return OtherProviderError
}

// ValidProviderError reports whether s may be recorded as a provider error
// type: one of providerErrors or OtherProviderError.
func ValidProviderError(s string) bool {
	return s == OtherProviderError || slices.Contains(providerErrors, s)
}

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

// streamEvent is what the provider failure rules read of one line of the
// event stream. Every field is read on its own and a field of an unexpected
// type reads as absent, so a line whose type is known is judged by its type
// whatever else it holds.
type streamEvent struct {
	Type string
	// Timestamp and NextRetryAt are Unix milliseconds on OpenCode's clock;
	// RetryAfter is milliseconds (error.retryAfterMs, else retryAfterMs).
	Timestamp, NextRetryAt, RetryAfter int64
	Failure                            ProviderFailure
}

func readEvent(line []byte) streamEvent {
	var top map[string]json.RawMessage
	var ev streamEvent
	if json.Unmarshal(line, &top) != nil {
		return ev
	}
	ev.Type = text(top["type"])
	ev.Timestamp = whole(top["timestamp"])
	ev.NextRetryAt = whole(top["nextRetryAt"])
	ev.RetryAfter = whole(top["retryAfterMs"])
	var detail map[string]json.RawMessage
	if json.Unmarshal(top["error"], &detail) != nil {
		return ev
	}
	ev.RetryAfter = cmp.Or(whole(detail["retryAfterMs"]), ev.RetryAfter)
	status := whole(detail["status"])
	var data map[string]json.RawMessage
	if json.Unmarshal(detail["data"], &data) == nil {
		status = cmp.Or(whole(data["statusCode"]), status)
	}
	if ValidProviderStatus(int(status)) {
		ev.Failure.Status = int(status)
	}
	ev.Failure.Error = providerErrorType(cmp.Or(text(detail["type"]), text(detail["name"])))
	return ev
}

// text is a JSON string's value, "" for anything else.
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// whole is a JSON number (or a string holding one) as a positive whole
// number, 0 for anything else.
func whole(raw json.RawMessage) int64 {
	var f float64
	if json.Unmarshal(raw, &f) != nil {
		s := text(raw)
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(s), 64); err != nil {
			return 0
		}
	}
	if f < 1 || f > 1<<53 || f != math.Trunc(f) {
		return 0
	}
	return int64(f)
}

// eventFailure reads the provider failure of an error or retry event (both
// shapes, docs/REVIEW.md#공급자가-계속-실패할-때); nil when the line is neither or names
// neither a status nor a type.
func eventFailure(line []byte) *ProviderFailure {
	ev := readEvent(line)
	if (ev.Type != "error" && ev.Type != retryEvent) || ev.Failure == (ProviderFailure{}) {
		return nil
	}
	return &ev.Failure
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
	// clockSkew is how far an event's timestamp may be from the worker's
	// clock and still be read: beyond it OpenCode's clock is not the
	// worker's and the worker's own clock times the row.
	clockSkew = time.Minute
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
// errorEventReason). A bare 403 or 404 is an authentication failure or a
// model not found like OpenCode's typed ones; only the typed ones
// (typedFailure) hold the model for the rest of the attempt.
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

// typedFailure reports whether f is an authentication failure or a model
// not found that OpenCode itself typed so (or a 401): the provider refused
// the account or does not serve the model, and every later call would be
// refused the same way. A bare 403 or 404 may as well be a proxy or a path
// refusing one request.
func typedFailure(f ProviderFailure) bool {
	switch f.Error {
	case "provider.auth", "ProviderAuthError", "provider.no-route", "ProviderModelNotFoundError", "ModelNotFoundError":
		return true
	}
	return f.Status == 401
}

// retryWatch reads a call's event stream while OpenCode runs
// (executor.Spec.OnStdout) and cancels the call with errProviderFailing
// when retryVerdict ends it. It keeps only the failure it ended on and how
// many notices in a row came before it or before the run's error event.
type retryWatch struct {
	ctx  context.Context
	stop context.CancelCauseFunc
	now  func() time.Time

	mu          sync.Mutex
	line        []byte
	overflow    bool
	consecutive int
	// first is the worker's time of the row's first notice, firstStamp
	// OpenCode's (zero when that notice had no usable timestamp).
	first, firstStamp time.Time
	reason            string
	failure           ProviderFailure
	// ended is the row's length at the notice the watch ended the call on;
	// beforeError the row's length when the last error event came.
	ended, beforeError int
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

// event judges one complete line. Only a line whose type is retry continues
// the row; every other line, an unreadable one included, starts it again.
func (w *retryWatch) event(line []byte) {
	ev := readEvent(line)
	if ev.Type != retryEvent {
		if ev.Type == "error" {
			w.beforeError = w.consecutive
		}
		w.consecutive = 0
		return
	}
	now := w.now()
	// The row's length is read on OpenCode's own clock (each event's
	// timestamp) when the row's first notice and this one both give one
	// close to the worker's; otherwise on the worker's, so that the two
	// clocks are never mixed in one length.
	var stamp time.Time
	if ev.Timestamp > 0 {
		if t := time.UnixMilli(ev.Timestamp); t.Sub(now).Abs() <= clockSkew {
			stamp = t
		}
	}
	if w.consecutive == 0 {
		w.first, w.firstStamp = now, stamp
	}
	w.consecutive++
	since := now.Sub(w.first)
	if !stamp.IsZero() && !w.firstStamp.IsZero() {
		since = stamp.Sub(w.firstStamp)
	}
	wait := time.Duration(-1)
	switch {
	case ev.NextRetryAt > 0 && ev.Timestamp > 0:
		// Both on OpenCode's clock, however far it is from the worker's.
		wait = max(0, time.UnixMilli(ev.NextRetryAt).Sub(time.UnixMilli(ev.Timestamp)))
	case ev.RetryAfter > 0:
		wait = time.Duration(ev.RetryAfter) * time.Millisecond
	case ev.NextRetryAt > 0:
		wait = max(0, time.UnixMilli(ev.NextRetryAt).Sub(now))
	}
	left := time.Duration(-1)
	if dl, ok := w.ctx.Deadline(); ok {
		left = dl.Sub(now)
	}
	if reason := retryVerdict(ev.Failure, w.consecutive, since, wait, left); reason != "" {
		w.reason, w.failure, w.ended = reason, ev.Failure, w.consecutive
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

// repeated reports whether the provider failed request after request: the
// watch ended the call at the transientRetries-th notice in a row or later,
// or the run's error event came after that many.
func (w *retryWatch) repeated() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.reason != "" {
		return w.ended >= transientRetries
	}
	return w.beforeError >= transientRetries
}

// The record of a provider failure of an attempt: later calls of the same
// attempt (Request.Scratch) to the same model do not call it again while it
// holds (docs/REVIEW.md#공급자가-계속-실패할-때, A136). It is a file in the attempt's
// scratch directory, so it lives exactly as long as the attempt's other
// review state and needs nothing shared between processes.
//
//   - A typed authentication failure or model not found (typedFailure)
//     holds for the rest of the attempt.
//   - A provider that failed request after request (retryWatch.repeated)
//     holds for providerHold.
//   - Any other failure of the provider (a bare 403 or 404, a rate limit or
//     a 5xx of one request) is a strike: it holds nothing, and the next call
//     of the attempt that fails the same way (reason, status and type)
//     within providerHold holds for providerHold.
const (
	// providerHold is how long a provider that was unavailable or rate
	// limited is not called again; the first call after it tries again.
	providerHold = 10 * time.Minute
	heldPrefix   = "opencode.provider-failure-"
	// heldLimit bounds the record read; a longer file is no record.
	heldLimit = 4 << 10
)

type heldFailure struct {
	Reason string `json:"reason"`
	Status int    `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
	// Until is the end of the hold (Unix seconds); 0 holds for the rest of
	// the attempt. A strike's Until is when a second failure no longer
	// counts.
	Until  int64 `json:"until,omitempty"`
	Strike bool  `json:"strike,omitempty"`
}

func heldPath(scratch, model string) string {
	sum := sha256.Sum256([]byte(model))
	return filepath.Join(scratch, heldPrefix+hex.EncodeToString(sum[:8])+".json")
}

// holdFailure records reply's provider failure for the attempt's later
// calls of model. A failure to write leaves the later calls to find out for
// themselves.
func holdFailure(scratch, model string, reply Reply, now time.Time) {
	f := reply.Provider
	if f == nil || reply.ProviderEarlier || !ProviderReason(reply.Reason) {
		return
	}
	h := heldFailure{Reason: reply.Reason, Status: f.Status, Error: f.Error, Until: now.Add(providerHold).Unix()}
	switch {
	case (reply.Reason == ReasonAuthFailed || reply.Reason == ReasonModelNotFound) && typedFailure(*f):
		h.Until = 0
	case reply.providerRepeated && (reply.Reason == "model_unavailable" || reply.Reason == "model_rate_limited"):
	case strikeWorthy(reply.Reason, *f):
		prev, ok := readHeld(scratch, model)
		if ok && !prev.Strike && (prev.Until == 0 || now.Unix() < prev.Until) {
			// A concurrent call's hold stays.
			return
		}
		h.Strike = !ok || !prev.Strike || now.Unix() >= prev.Until ||
			prev.Reason != h.Reason || prev.Status != h.Status || prev.Error != h.Error
	default:
		return
	}
	data, err := json.Marshal(h)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(scratch, heldPrefix+"*.tmp")
	if err != nil {
		return
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), heldPath(scratch, model))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
}

// clearStrike removes the attempt's strike for model after a call it
// answered: two failures of one request each, with answers between them,
// are not a provider that keeps failing. A hold stays.
func clearStrike(scratch, model string) {
	if h, ok := readHeld(scratch, model); ok && h.Strike {
		_ = os.Remove(heldPath(scratch, model))
	}
}

// strikeWorthy reports whether a failure of one request may be the
// provider's own that later calls would meet too: an authentication
// failure, a model not found, a rate limit or a 5xx. Another 4xx the
// provider refused one request with and OpenCode's own errors are the
// call's alone.
func strikeWorthy(reason string, f ProviderFailure) bool {
	switch reason {
	case ReasonAuthFailed, ReasonModelNotFound, "model_rate_limited":
		return true
	case "model_unavailable":
		return f.Status >= 500
	}
	return false
}

// providerSide reports whether an error event's detail is the provider's
// answer: it names an HTTP status, or an error type of OpenCode's provider
// classes (providerErrors). OpenCode's own errors (2.x unknown, a file not
// found) are not.
func providerSide(f ProviderFailure) bool {
	return f.Status != 0 || slices.Contains(providerErrors, f.Error)
}

// heldReason is the failure an earlier call of the attempt recorded for
// model and that still holds; ok false when there is none (a strike holds
// nothing).
func heldReason(scratch, model string, now time.Time) (heldFailure, bool) {
	h, ok := readHeld(scratch, model)
	if !ok || h.Strike || (h.Until != 0 && now.Unix() >= h.Until) {
		return heldFailure{}, false
	}
	return h, true
}

// readHeld reads the attempt's record for model. Only a regular file of at
// most heldLimit bytes, opened without following a link, is read: anything
// else (a FIFO, a link, a larger file) is no record and never blocks. The
// record is the worker's own file in the attempt's scratch directory; code
// running as the worker's account could forge it, as it could the call
// records themselves.
func readHeld(scratch, model string) (heldFailure, bool) {
	file, err := openHeld(heldPath(scratch, model))
	if err != nil {
		return heldFailure{}, false
	}
	defer file.Close()
	if st, err := file.Stat(); err != nil || !st.Mode().IsRegular() {
		return heldFailure{}, false
	}
	data, err := io.ReadAll(io.LimitReader(file, heldLimit+1))
	if err != nil || len(data) > heldLimit {
		return heldFailure{}, false
	}
	var h heldFailure
	if json.Unmarshal(data, &h) != nil || !ProviderReason(h.Reason) {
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

// TransientFailure reports whether a call that ended before any output may
// succeed if sent again in a new session: a rate limit, a timeout, or a
// provider that failed in transport or on its side (5xx, 408, 429, a
// transport, timeout, internal or unknown error type), or a call the step
// limit cut. An authentication failure, a model the provider does not
// serve, a request the provider refuses as such (invalid request, content
// filter, a quota or budget, an unsupported operation) and any other 4xx
// answer the same way again, so they are not transient.
func TransientFailure(r Reply) bool {
	switch r.Reason {
	case "model_rate_limited", "model_timeout":
		return true
	case ReasonStepTimeout:
		// A call the step limit cut may answer in a new session; one not
		// sent because the attempt holds the model would not (A190).
		return !r.StepEarlier
	case "model_unavailable":
	default:
		return false
	}
	f := r.Provider
	if f == nil {
		return true
	}
	switch f.Error {
	case "provider.auth", "ProviderAuthError", "provider.no-route", "ProviderModelNotFoundError", "ModelNotFoundError",
		"provider.invalid-request", "provider.content-filter", "provider.budget-limit", "provider.model-budget-limit", "provider.quota",
		"provider.chatgpt-limit", "provider.chatgpt-workspace-limit", "provider.go-limit", "provider.unsupported-operation":
		return false
	}
	switch {
	case f.Status == 408 || f.Status == 429 || f.Status >= 500:
		return true
	case f.Status >= 400:
		return false
	}
	return true
}
