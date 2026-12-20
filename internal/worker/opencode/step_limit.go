package opencode

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The step limit of a session-role call (docs/REVIEW.md#세션-호출, A190). A
// model that falls into a long loop inside one step keeps that step open,
// with no event on the stream, for as long as the message's time limit
// allows. A session-role call is cut when no complete event line has come
// for SessionStepLimit (the time from the process start to the first event
// counts the same way); the reason is ReasonStepTimeout. A single-answer
// call has no step limit.
const (
	// SessionStepLimit is the longest a session-role call goes without an
	// event. Healthy steps of the measured setup took 2 to 130 seconds.
	SessionStepLimit = 5 * time.Minute
	// ReasonStepTimeout: the call was cut because no event came for the
	// step limit, or (Reply.StepEarlier) not sent because the attempt holds
	// the model for steps that never end.
	ReasonStepTimeout = "model_step_timeout"
	// ReasonStepOutputCap: a session message the provider stopped at its
	// output cap (finish reason length; on 2.x after OpenCode's own two
	// continuations, or with a step that ended so before a continuation
	// answered). Its text, if any, is no answer. Unlike the step limit the
	// process ended by itself, and a fresh try may not end the same way
	// (A196).
	ReasonStepOutputCap = "model_step_output_cap"
	// stepStrikes is how many session-role calls in a row of one attempt,
	// cut by the step limit before finishing any step, hold the model for
	// the rest of the attempt.
	stepStrikes = 4
	stepPrefix  = "opencode.step-limit-"
)

// errStepLimit is the cause a session-role call is cancelled with when no
// event came for the step limit.
var errStepLimit = errors.New("no model event for the step limit")

// stepWatch cancels a call whose event stream stays silent for limit: every
// chunk that completes a line starts the wait again.
type stepWatch struct {
	limit time.Duration
	timer *time.Timer
}

func newStepWatch(limit time.Duration, stop func(error)) *stepWatch {
	return &stepWatch{limit: limit, timer: time.AfterFunc(limit, func() { stop(errStepLimit) })}
}

func (w *stepWatch) feed(chunk []byte) {
	if bytes.IndexByte(chunk, '\n') >= 0 {
		w.timer.Reset(w.limit)
	}
}

func (w *stepWatch) close() { w.timer.Stop() }

// stepLimitOf is the configuration's step limit (SessionStepLimit unless a
// test set its own).
func (cfg Config) stepLimitOf() time.Duration {
	if cfg.stepLimit > 0 {
		return cfg.stepLimit
	}
	return SessionStepLimit
}

// stepFinished reports whether the stream holds a step_finish event: the
// call completed at least one step.
func stepFinished(raw []byte) bool {
	for line := range bytes.Lines(raw) {
		var event struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &event) == nil && event.Type == "step_finish" {
			return true
		}
	}
	return false
}

// The attempt's record of step-limit strikes for one model: a file per
// strike (each its own, so parallel workers of the attempt never lose one)
// and a hold file once stepStrikes are present. The hold stays for the rest
// of the attempt; a call that finished a step removes the strikes, not the
// hold. Like the provider hold, the files live in the attempt's scratch
// directory.
func stepBase(model string) string {
	sum := sha256.Sum256([]byte(model))
	return stepPrefix + hex.EncodeToString(sum[:8])
}

func stepHoldPath(scratch, model string) string {
	return filepath.Join(scratch, stepBase(model)+".hold")
}

// stepMu orders one process's strike writers; files order the rest.
var stepMu sync.Mutex

// stepHeld reports whether the attempt holds model for the step limit: the
// hold file is a regular file opened without following a link.
func stepHeld(scratch, model string) bool {
	f, err := openHeld(stepHoldPath(scratch, model))
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	return err == nil && st.Mode().IsRegular()
}

// strikeStep records one call cut by the step limit before it finished a
// step, and holds the model when stepStrikes strikes are present. A failure
// to write leaves the later calls to find out for themselves.
func strikeStep(scratch, model string) {
	stepMu.Lock()
	defer stepMu.Unlock()
	base := stepBase(model)
	f, err := os.CreateTemp(scratch, base+".strike-*")
	if err != nil {
		return
	}
	_ = f.Close()
	if countStrikes(scratch, base) < stepStrikes {
		return
	}
	tmp, err := os.CreateTemp(scratch, base+".hold-*.tmp")
	if err != nil {
		return
	}
	_ = tmp.Close()
	if err := os.Rename(tmp.Name(), stepHoldPath(scratch, model)); err != nil {
		_ = os.Remove(tmp.Name())
	}
}

func countStrikes(scratch, base string) int {
	entries, err := os.ReadDir(scratch)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), base+".strike-") && e.Type().IsRegular() {
			n++
		}
	}
	return n
}

// clearStepStrikes removes the attempt's strikes for model after a call
// that finished a step; a hold stays.
func clearStepStrikes(scratch, model string) {
	stepMu.Lock()
	defer stepMu.Unlock()
	base := stepBase(model)
	entries, err := os.ReadDir(scratch)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), base+".strike-") {
			_ = os.Remove(filepath.Join(scratch, e.Name()))
		}
	}
}

// noteStep updates the attempt's strikes after a session-role call that ran
// with confirmed cleanup. A call the provider stopped at its output cap
// finished its steps only because the cap ended them: it neither strikes
// nor clears the strikes (A196).
func noteStep(scratch, model string, reply Reply) {
	switch {
	case reply.StepEarlier || reply.Cleanup != executor.CleanupConfirmed:
	case reply.CapStopped():
	case reply.StepDone:
		clearStepStrikes(scratch, model)
	case reply.Reason == ReasonStepTimeout:
		strikeStep(scratch, model)
	}
}

// Leading reasoning blocks a session answer may open with (A190):
// some models put their reasoning into the visible text.
var reasoningTags = [][2]string{{"[THINK]", "[/THINK]"}, {"<think>", "</think>"}}

// stripReasoning removes one leading reasoning block from a session answer:
// optional whitespace, an opening tag, everything to the first closing tag,
// and the whitespace after it. An opening tag with no closing tag makes the
// whole text reasoning (""). Any other text is returned as it is.
func stripReasoning(text string) string {
	rest := strings.TrimLeftFunc(text, unicode.IsSpace)
	for _, tag := range reasoningTags {
		body, ok := strings.CutPrefix(rest, tag[0])
		if !ok {
			continue
		}
		_, after, closed := strings.Cut(body, tag[1])
		if !closed {
			return ""
		}
		return strings.TrimLeftFunc(after, unicode.IsSpace)
	}
	return text
}

// emptyCappedStep reports whether a step the provider stopped at its output
// cap left nothing to continue: no tool call, and text that is blank or one
// closed leading reasoning block with only whitespace after it. A step whose
// reasoning block the cap left open is not empty: OpenCode's continuation
// goes on inside that block, so the next step's text may be the rest of the
// reasoning with no opening tag (A196).
func emptyCappedStep(text string, tool bool) bool {
	if tool {
		return false
	}
	rest := strings.TrimLeftFunc(text, unicode.IsSpace)
	if rest == "" {
		return true
	}
	for _, tag := range reasoningTags {
		body, ok := strings.CutPrefix(rest, tag[0])
		if !ok {
			continue
		}
		_, after, closed := strings.Cut(body, tag[1])
		return closed && strings.TrimSpace(after) == ""
	}
	return false
}
