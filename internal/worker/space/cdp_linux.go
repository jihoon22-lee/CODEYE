package space

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"
)

// cdp speaks the Chrome DevTools Protocol over the browser's debugging pipe:
// JSON messages, each ended by a NUL.
type cdp struct {
	out   io.WriteCloser
	event func(session, method string, params json.RawMessage)
	wait  time.Duration // for one answer; a page that hangs gives none

	mu      sync.Mutex
	n       int
	waiting map[int]chan cdpMessage
	gone    chan struct{} // the browser closed the pipe
}

type cdpMessage struct {
	ID      int             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Session string          `json:"sessionId"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

const (
	cdpWait = 20 * time.Second
	// maxCDPMessage bounds one message: a screenshot of the largest page.
	maxCDPMessage = 128 << 20
)

var errBrowserGone = errors.New("the browser ended")

// newCDP reads in until its end. event runs on the reading goroutine and
// must not wait for an answer.
func newCDP(in io.Reader, out io.WriteCloser, event func(session, method string, params json.RawMessage)) *cdp {
	c := &cdp{out: out, event: event, wait: cdpWait, waiting: map[int]chan cdpMessage{}, gone: make(chan struct{})}
	go c.read(in)
	return c
}

func (c *cdp) read(in io.Reader) {
	defer func() {
		c.mu.Lock()
		close(c.gone)
		c.mu.Unlock()
	}()
	r := bufio.NewReaderSize(in, 64<<10)
	var b []byte
	for {
		part, err := r.ReadSlice(0)
		if b = append(b, part...); errors.Is(err, bufio.ErrBufferFull) && len(b) < maxCDPMessage {
			continue
		}
		if err != nil {
			return
		}
		var m cdpMessage
		if json.Unmarshal(b[:len(b)-1], &m) == nil {
			if m.ID == 0 {
				c.event(m.Session, m.Method, m.Params)
			} else {
				c.mu.Lock()
				w := c.waiting[m.ID]
				delete(c.waiting, m.ID)
				c.mu.Unlock()
				if w != nil {
					w <- m
				}
			}
		}
		b = b[:0]
	}
}

// send starts one method and returns what waits for its answer.
func (c *cdp) send(session, method string, params any) func(ctx context.Context, result any) error {
	if params == nil {
		params = struct{}{}
	}
	answer := make(chan cdpMessage, 1)
	c.mu.Lock()
	c.n++
	id := c.n
	c.waiting[id] = answer
	b, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params, "sessionId": session})
	if session == "" {
		b, err = json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	}
	if err == nil {
		_, err = c.out.Write(append(b, 0))
	}
	c.mu.Unlock()
	return func(ctx context.Context, result any) error {
		defer func() {
			c.mu.Lock()
			delete(c.waiting, id)
			c.mu.Unlock()
		}()
		if err != nil {
			return errBrowserGone
		}
		t := time.NewTimer(c.wait)
		defer t.Stop()
		select {
		case m := <-answer:
			if m.Error != nil {
				return errors.New(method + ": " + m.Error.Message)
			}
			if result == nil {
				return nil
			}
			return json.Unmarshal(m.Result, result)
		case <-c.gone:
			return errBrowserGone
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return errPageHangs
		}
	}
}

var errPageHangs = errors.New("the page does not answer")

func (c *cdp) call(ctx context.Context, session, method string, params, result any) error {
	return c.send(session, method, params)(ctx, result)
}
