package space

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

//go:embed page.js
var pageScript string

const (
	// browserStartWait is how long a browser may take to come up: a loaded
	// machine needs far longer than for an answer of a running one.
	browserStartWait = 60 * time.Second
	// stepWait bounds one step, settling included.
	stepWait = 75 * time.Second
	// settleMost is how long a step waits for the page to come to rest.
	settleMost                  = 8 * time.Second
	defaultWidth, defaultHeight = 1280, 900
	narrowWidth                 = 600
	// The bounds of a step's text, in bytes: together below what OpenCode
	// passes on whole.
	maxPageText     = 12 << 10
	maxControlText  = 14 << 10
	maxProblemText  = 6 << 10
	maxProblems     = 1000
	browserDownload = "/tmp/downloads"
)

// browserFlags start a browser nobody sees and that asks nothing of the
// outside: it reaches the space's loopback only, also where the package
// gateway is open.
var browserFlags = []string{
	"--headless=new", "--remote-debugging-pipe", "--no-sandbox", "--no-proxy-server", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
	"--disable-background-networking", "--disable-component-update", "--disable-sync", "--disable-extensions", "--disable-breakpad", "--disable-crash-reporter",
	"--disable-features=Translate,OptimizationHints,MediaRouter,BackForwardCache", "--metrics-recording-only", "--password-store=basic", "--mute-audio", "--hide-scrollbars",
	"--lang=ko",
}

// browser is the space's running Chromium.
type browser struct {
	conn    *cdp
	context string // the browser context: its cookies and storage
	width   int
	height  int

	mu       sync.Mutex
	pages    []page // the last one is shown
	opening  int    // windows the page opened that are not attached yet
	problems []string
	told     int // problems a step has told already
	notes    []string
	requests map[string]string // of the running requests: method and URL
}

type page struct{ target, session string }

// Browser carries out one step in the space's browser and says what the
// page shows then. The first step starts the browser. Every step that
// reaches it is a numbered command of the record.
func (s *Space) Browser(ctx context.Context, action BrowserAction) (Reply, error) {
	if !s.find.any() {
		return Reply{}, &Refusal{RefuseNoBrowser, s.find.missing}
	}
	if err := action.check(); err != nil {
		return Reply{}, &Refusal{RefuseAction, err.Error()}
	}
	s.pages.Lock()
	defer s.pages.Unlock()
	ctx, cancel := context.WithTimeout(ctx, stepWait)
	defer cancel()
	s.mu.Lock()
	closing := s.closing
	s.mu.Unlock()
	if closing {
		return Reply{}, errEnded
	}
	b, note := s.page, ""
	if b != nil {
		select {
		case <-b.conn.gone:
			_ = b.conn.out.Close()
			b, note = nil, "the browser had ended and was started again: cookies, storage and the open page are gone"
		default:
		}
	}
	if b == nil {
		var err error
		if b, err = s.startBrowser(ctx); err != nil {
			if errors.Is(err, errEnded) || ctx.Err() != nil {
				return Reply{}, err
			}
			return Reply{}, &Refusal{RefuseNoBrowser, "the browser did not start: " + s.attempt.redact.text(err.Error())}
		}
		s.page = b
	}

	a := s.attempt
	rec := a.record(s.stage.ID, KindBrowser, "", action.String())
	out, err := newCapture(filepath.Join(a.OutputDir(), rec.ID+".log"), a.redact, a.fileLimit)
	if err != nil {
		return Reply{}, err
	}
	did := b.step(ctx, action)
	r := Reply{Note: note}
	image := ""
	if did.image != nil {
		if image, err = a.saveImage(action.Name, did.image); err != nil {
			did.failed, did.text = "the picture could not be saved", ""
		} else {
			r.Image, did.text = did.image, "saved "+image+"\n"+did.text
		}
	}
	if did.failed != "" {
		did.text = did.failed + "\n" + did.text
	}
	out.add([]byte(did.text))
	digest, _ := out.finish()
	total, dropped := out.size()
	now := time.Now().UTC()
	r.Command = a.update(rec, func(c *Command) {
		c.EndedAt, c.Image, c.Output, c.OutputBytes, c.OutputDropped, c.OutputSHA256 = &now, image, rec.ID+".log", total, dropped, digest
		if did.shown != "" {
			c.Command = a.redact.text(did.shown)
		}
		c.State = StateExited
		if did.failed != "" {
			c.State = StateNotStarted
		}
	})
	r.Output = a.redact.text(strings.ToValidUTF8(did.text, "\uFFFD"))
	return r, nil
}

// check says what is wrong with an action before the browser sees it.
func (a BrowserAction) check() error {
	switch a.Action {
	case "look", "errors", "back", "reload", "reset":
	case "open":
		u, err := url.Parse(a.URL)
		if err == nil && u.Scheme == "file" && (u.Host == "" || u.Host == "localhost") && strings.HasPrefix(path.Clean(u.Path), WorkDir+"/") {
			return nil
		}
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || len(loopbackAddrs(u)) == 0 {
			return errors.New("open needs a url of an app started here, for example http://127.0.0.1:3000/, or file://" + WorkDir + "/...")
		}
	case "click", "type", "select":
		if a.Ref < 1 {
			return errors.New(a.Action + " needs ref, the control's number in the last list")
		}
		if a.Action == "select" && a.Text == "" {
			return errors.New("select needs text, the option's label or value")
		}
	case "press":
		if _, _, err := parseKey(a.Key); err != nil {
			return err
		}
	case "screenshot":
	case "resize":
		if a.Width < 200 || a.Width > 4096 || a.Height != 0 && (a.Height < 200 || a.Height > 4096) {
			return errors.New("resize needs width and height from 200 to 4096")
		}
	default:
		return errors.New("action is one of open, look, click, type, select, press, screenshot, errors, back, reload, resize, reset")
	}
	return nil
}

// String is the action as the record shows it until the control's name is
// known.
func (a BrowserAction) String() string {
	switch a.Action {
	case "open":
		return "browser open " + a.URL
	case "click":
		return fmt.Sprintf("browser click [%d]", a.Ref) + a.times()
	case "type", "select":
		return fmt.Sprintf("browser %s %q [%d]", a.Action, a.Text, a.Ref)
	case "press":
		return "browser press " + a.Key
	case "screenshot":
		return strings.TrimSpace("browser screenshot " + a.Name)
	case "resize":
		return fmt.Sprintf("browser resize %d", a.Width)
	}
	return "browser " + a.Action
}

func (a BrowserAction) times() string {
	if a.Times > 1 {
		return fmt.Sprintf(" %d times", a.Times)
	}
	return ""
}

// startBrowser starts Chromium in the space with its debugging pipe on
// descriptors 3 and 4. It is part of the space, not a command of the model's:
// it has no number, and only the space's end stops it.
func (s *Space) startBrowser(ctx context.Context) (*browser, error) {
	s.mu.Lock()
	s.browsers++
	id := "browser" + strconv.Itoa(s.browsers)
	s.mu.Unlock()
	log, err := os.OpenFile(filepath.Join(s.dir, id+".log"), os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	null, err := os.Open(os.DevNull)
	if err != nil {
		return nil, err
	}
	defer null.Close()
	commandsRead, commands, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer commandsRead.Close()
	answers, answersWrite, err := os.Pipe()
	if err != nil {
		_ = commands.Close()
		return nil, err
	}
	defer answersWrite.Close()
	argv := append(append([]string{s.find.executable}, browserFlags...), "--user-data-dir=/tmp/codeye-"+id, "about:blank")
	if _, err := s.ask(ctx, request{Op: opSpawn, ID: id, Argv: argv, Env: s.env, Dir: WorkDir}, null, log, log, commandsRead, answersWrite); err != nil {
		_, _ = commands.Close(), answers.Close()
		return nil, err
	}
	b := &browser{width: defaultWidth, height: defaultHeight, requests: map[string]string{}}
	b.conn = newCDP(answers, commands, b.on)
	b.conn.wait = browserStartWait
	go func() { <-b.conn.gone; _ = answers.Close() }()
	started, cancel := context.WithTimeout(ctx, browserStartWait)
	defer cancel()
	if err := b.conn.call(started, "", "Target.setDiscoverTargets", map[string]any{"discover": true}, nil); err != nil {
		_ = commands.Close()
		if errors.Is(err, errPageHangs) || errors.Is(err, context.DeadlineExceeded) {
			err = fmt.Errorf("it did not answer for %s", browserStartWait)
		}
		return nil, fmt.Errorf("%w: %s", err, lastLines(log))
	}
	if err := b.reset(started); err != nil {
		_ = commands.Close()
		return nil, err
	}
	b.conn.wait = s.answerWait
	return b, nil
}

// lastLines is the end of what the browser wrote before it gave up.
func lastLines(f *os.File) string {
	b := make([]byte, 600)
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	n, _ := f.ReadAt(b, max(0, st.Size()-int64(len(b))))
	return strings.Join(strings.Fields(strings.ToValidUTF8(string(b[:n]), "")), " ")
}

// reset opens an empty page in a new browser context: no cookies, no
// storage, logged out.
func (b *browser) reset(ctx context.Context) error {
	old := b.context
	var made struct {
		Context string `json:"browserContextId"`
		Target  string `json:"targetId"`
	}
	if err := b.conn.call(ctx, "", "Target.createBrowserContext", nil, &made); err != nil {
		return err
	}
	b.mu.Lock()
	b.context, b.pages, b.opening, b.problems, b.told, b.notes = made.Context, nil, 0, nil, 0, nil
	clear(b.requests)
	b.mu.Unlock()
	if old != "" {
		_ = b.conn.call(ctx, "", "Target.disposeBrowserContext", map[string]any{"browserContextId": old}, nil)
	}
	_ = b.conn.call(ctx, "", "Browser.setDownloadBehavior", map[string]any{"behavior": "allow", "browserContextId": made.Context, "downloadPath": browserDownload, "eventsEnabled": true}, nil)
	if err := b.conn.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank", "browserContextId": made.Context}, &made); err != nil {
		return err
	}
	return b.attach(ctx, made.Target)
}

// attach makes target the page the next steps see.
func (b *browser) attach(ctx context.Context, target string) error {
	var got struct {
		Session string `json:"sessionId"`
	}
	if err := b.conn.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target, "flatten": true}, &got); err != nil {
		return err
	}
	for _, domain := range []string{"Page", "Runtime", "Network", "Log"} {
		if err := b.conn.call(ctx, got.Session, domain+".enable", nil, nil); err != nil {
			return err
		}
	}
	b.mu.Lock()
	b.pages = append(b.pages, page{target, got.Session})
	b.mu.Unlock()
	return b.size(ctx)
}

// size gives the page its window. A narrow one stays a desktop browser's: a
// phone would zoom a page that is too wide out until it fits, and hide that.
func (b *browser) size(ctx context.Context) error {
	return b.conn.call(ctx, b.session(), "Emulation.setDeviceMetricsOverride", map[string]any{"width": b.width, "height": b.height, "deviceScaleFactor": 1, "mobile": false}, nil)
}

func (b *browser) session() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.pages) == 0 {
		return ""
	}
	return b.pages[len(b.pages)-1].session
}

func (b *browser) problem(format string, v ...any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.problems) < maxProblems {
		b.problems = append(b.problems, cutOneLine(fmt.Sprintf(format, v...), 400))
	}
}

func (b *browser) note(format string, v ...any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.notes) < 20 {
		b.notes = append(b.notes, cutOneLine(fmt.Sprintf(format, v...), 400))
	}
}

func cutOneLine(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= most {
		return s
	}
	return clipText(s, most) + "..."
}

// clipText is the first at most n bytes of s, whole characters.
func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// on takes the browser's events. It runs on the reading goroutine, so what
// has to ask the browser something does so on its own.
func (b *browser) on(session, method string, raw json.RawMessage) {
	var p struct {
		RequestID string `json:"requestId"`
		Type      string `json:"type"`
		Message   string `json:"message"`
		Request   struct{ Method, URL string }
		Response  struct {
			Status int
			URL    string
		}
		ErrorText string
		Canceled  bool
		Args      []struct {
			Value       any
			Description string
		}
		ExceptionDetails struct {
			Text      string
			Exception struct{ Description string }
		}
		Entry struct{ Source, Level, Text string }
		// Target events.
		TargetInfo struct {
			TargetID string `json:"targetId"`
			Type     string
			OpenerID string `json:"openerId"`
		}
		TargetID          string `json:"targetId"`
		SuggestedFilename string
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	key := session + " " + p.RequestID
	switch method {
	case "Runtime.exceptionThrown":
		text := p.ExceptionDetails.Exception.Description
		if text == "" {
			text = p.ExceptionDetails.Text
		}
		b.problem("script error: %s", text)
	case "Runtime.consoleAPICalled":
		if p.Type == "error" || p.Type == "warning" || p.Type == "assert" {
			var words []string
			for _, a := range p.Args {
				if a.Value != nil {
					words = append(words, fmt.Sprint(a.Value))
				} else {
					words = append(words, a.Description)
				}
			}
			b.problem("console %s: %s", p.Type, strings.Join(words, " "))
		}
	case "Log.entryAdded":
		// Failed requests come as network events, with their method.
		if p.Entry.Level == "error" && p.Entry.Source != "network" {
			b.problem("%s: %s", p.Entry.Source, p.Entry.Text)
		}
	case "Network.requestWillBeSent":
		// A stream stays open for good: it is no reason to wait.
		if p.Type != "EventSource" && p.Type != "Ping" && p.Type != "Media" {
			b.mu.Lock()
			b.requests[key] = p.Request.Method + " " + p.Request.URL
			b.mu.Unlock()
		}
	case "Network.responseReceived":
		if p.Response.Status >= 400 && !strings.HasSuffix(p.Response.URL, "/favicon.ico") {
			b.mu.Lock()
			asked := b.requests[key]
			b.mu.Unlock()
			if asked == "" {
				asked = p.Response.URL
			}
			b.problem("HTTP %d: %s", p.Response.Status, asked)
		}
	case "Network.loadingFinished", "Network.loadingFailed":
		b.mu.Lock()
		asked, known := b.requests[key]
		delete(b.requests, key)
		b.mu.Unlock()
		if method == "Network.loadingFailed" && known && !p.Canceled && p.ErrorText != "" && !strings.HasSuffix(asked, "/favicon.ico") {
			b.problem("no answer (%s): %s", p.ErrorText, asked)
		}
	case "Page.javascriptDialogOpening":
		b.note("the page showed a dialog (%s): %q; it was accepted", p.Type, p.Message)
		b.conn.send(session, "Page.handleJavaScriptDialog", map[string]any{"accept": true})
	case "Browser.downloadWillBegin":
		b.note("the page started a download: %s/%s", browserDownload, p.SuggestedFilename)
	case "Target.targetCreated":
		b.mu.Lock()
		ours := p.TargetInfo.Type == "page" && slices.ContainsFunc(b.pages, func(x page) bool { return x.target == p.TargetInfo.OpenerID })
		if ours {
			b.opening++
		}
		b.mu.Unlock()
		if ours {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), cdpWait)
				defer cancel()
				err := b.attach(ctx, p.TargetInfo.TargetID)
				b.mu.Lock()
				b.opening--
				b.mu.Unlock()
				if err == nil {
					b.note("the page opened a new window; the next steps see that one")
				}
			}()
		}
	case "Target.targetDestroyed":
		b.mu.Lock()
		shown := len(b.pages) > 0 && b.pages[len(b.pages)-1].target == p.TargetID
		b.pages = slices.DeleteFunc(b.pages, func(x page) bool { return x.target == p.TargetID })
		back := shown && len(b.pages) > 0
		b.mu.Unlock()
		if back {
			b.note("the window closed; the next steps see the one before")
		}
	case "Inspector.targetCrashed":
		b.problem("the page crashed")
	}
}

// evaluate runs a method of page.js in the page.
func (b *browser) evaluate(ctx context.Context, call string, result any) error {
	var got struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	err := b.conn.call(ctx, b.session(), "Runtime.evaluate", map[string]any{"expression": strings.TrimSpace(pageScript) + "." + call, "returnByValue": true, "userGesture": true}, &got)
	switch {
	case err != nil:
		return err
	case got.Exception != nil:
		return errors.New("the page refused the step: " + got.Exception.Text)
	case len(got.Result.Value) == 0:
		return json.Unmarshal([]byte("null"), result)
	}
	return json.Unmarshal(got.Result.Value, result)
}

// settle waits until the page is loaded and no request runs. Its error is
// errPageHangs for a page whose script does not let go.
func (b *browser) settle(ctx context.Context) error {
	quiet := 0
	for end := time.Now().Add(settleMost); quiet < 4 && time.Now().Before(end); {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.conn.gone:
			return errBrowserGone
		case <-time.After(100 * time.Millisecond):
		}
		b.mu.Lock()
		busy := len(b.requests) > 0 || b.opening > 0
		b.mu.Unlock()
		if busy {
			quiet = 0
			continue
		}
		var got struct{ Result struct{ Value any } }
		if err := b.conn.call(ctx, b.session(), "Runtime.evaluate", map[string]any{"expression": "document.readyState", "returnByValue": true}, &got); err != nil || got.Result.Value != "complete" {
			quiet = 0
			if errors.Is(err, errPageHangs) {
				return err
			}
			continue
		}
		quiet++
	}
	b.mu.Lock()
	// What still runs is a request that never ends; the next step does not
	// wait for it again.
	clear(b.requests)
	b.mu.Unlock()
	return nil
}

// done is what one step did.
type done struct {
	shown  string // the action with the control's name
	text   string
	failed string // why the step did not happen
	image  []byte
}

func (b *browser) step(ctx context.Context, a BrowserAction) done {
	d := done{}
	err := b.act(ctx, a, &d)
	if err == nil && a.Action != "errors" && a.Action != "reset" {
		err = b.settle(ctx)
	}
	switch {
	case errors.Is(err, errPageHangs):
		// The step was carried out, and this is what the app does then.
		d.text = "the page hangs: it did not answer for " + b.conn.wait.String() + "; reset opens an empty one\n"
		return d
	case errors.Is(err, errBrowserGone):
		d.failed = "the browser ended; the next step starts a new one"
		return d
	case err != nil:
		d.failed = err.Error()
	}
	if ctx.Err() != nil {
		d.failed = "the step was given up"
		return d
	}
	switch a.Action {
	case "errors":
		d.text = b.allProblems()
		return d
	case "reset":
		if d.failed == "" {
			d.text = "a new empty session: no cookies, no storage, no page open\n"
		}
		return d
	}
	if a.Action == "screenshot" && d.failed == "" {
		var shot struct{ Data string }
		if err = b.conn.call(ctx, b.session(), "Page.captureScreenshot", map[string]any{"format": "png"}, &shot); err == nil {
			d.image, err = base64.StdEncoding.DecodeString(shot.Data)
		}
		if err != nil || len(d.image) == 0 {
			d.image, d.failed = nil, "no picture could be taken"
		}
	}
	text, err := b.look(ctx)
	if err != nil && d.failed == "" {
		d.failed = "the page could not be read: " + err.Error()
	}
	d.text += text
	return d
}

var errNoControl = errors.New("there is no such control on the page now; the list below is new")

// act does the action itself. An error says why it did not happen.
func (b *browser) act(ctx context.Context, a BrowserAction, d *done) error {
	page := b.session()
	if page == "" && a.Action != "reset" {
		return errors.New("no window is open; reset opens one")
	}
	call := func(method string, params map[string]any, result any) error {
		return b.conn.call(ctx, page, method, params, result)
	}
	switch a.Action {
	case "open":
		var got struct {
			ErrorText  string `json:"errorText"`
			IsDownload bool   `json:"isDownload"`
		}
		if err := call("Page.navigate", map[string]any{"url": a.URL}, &got); err != nil {
			return err
		}
		if got.ErrorText != "" && !got.IsDownload {
			b.note("the page did not open: %s", got.ErrorText)
		}
	case "click":
		var at *struct {
			X, Y     float64
			Name     string
			Disabled bool
			Covered  string
		}
		if err := b.evaluate(ctx, fmt.Sprintf("at(%d)", a.Ref), &at); err != nil {
			return err
		}
		if at == nil {
			return errNoControl
		}
		d.shown = fmt.Sprintf("browser click [%d] %q", a.Ref, at.Name) + a.times()
		if at.Disabled {
			b.note("the control is disabled")
		}
		if at.Covered != "" {
			b.note("something lies over the control and took the click: %s", at.Covered)
		}
		// The presses are sent without a pause between them: a second one
		// meets the page in the middle of the first one's work.
		var answers []func(context.Context, any) error
		for i := range max(a.Times, 1) {
			for _, kind := range []string{"mousePressed", "mouseReleased"} {
				answers = append(answers, b.conn.send(page, "Input.dispatchMouseEvent", map[string]any{"type": kind, "x": at.X, "y": at.Y, "button": "left", "clickCount": i + 1}))
			}
		}
		for _, wait := range answers {
			// A click that closes the window leaves its answers out.
			if err := wait(ctx, nil); errors.Is(err, errBrowserGone) || errors.Is(err, errPageHangs) {
				return err
			}
		}
	case "type":
		return b.enter(ctx, a, d, call)
	case "select":
		var got *struct {
			Name, How string
			Options   []string
		}
		if err := b.evaluate(ctx, fmt.Sprintf("option(%d,%s)", a.Ref, quoteJS(a.Text)), &got); err != nil {
			return err
		}
		if got == nil {
			return errNoControl
		}
		d.shown = fmt.Sprintf("browser select %q in [%d] %q", a.Text, a.Ref, got.Name)
		switch got.How {
		case "none":
			return errors.New("the control is no list of options; click it")
		case "locked":
			return errors.New("the control is disabled")
		case "missing":
			return fmt.Errorf("the list has no such option; it has: %s", strings.Join(got.Options, " | "))
		}
	case "press":
		k, modifiers, err := parseKey(a.Key)
		if err != nil {
			return err
		}
		down := map[string]any{"type": "rawKeyDown", "key": k.key, "code": k.code, "windowsVirtualKeyCode": k.vk, "modifiers": modifiers}
		if k.text != "" && modifiers&^8 == 0 {
			down["type"], down["text"] = "keyDown", k.text
		}
		if err := call("Input.dispatchKeyEvent", down, nil); err != nil {
			return err
		}
		return call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": k.key, "code": k.code, "windowsVirtualKeyCode": k.vk, "modifiers": modifiers}, nil)
	case "back":
		var history struct {
			CurrentIndex int
			Entries      []struct{ ID int }
		}
		if err := call("Page.getNavigationHistory", nil, &history); err != nil {
			return err
		}
		if history.CurrentIndex < 1 || history.CurrentIndex > len(history.Entries) {
			return errors.New("there is no page before this one")
		}
		return call("Page.navigateToHistoryEntry", map[string]any{"entryId": history.Entries[history.CurrentIndex-1].ID}, nil)
	case "reload":
		return call("Page.reload", nil, nil)
	case "resize":
		b.width = a.Width
		if a.Height != 0 {
			b.height = a.Height
		}
		d.shown = fmt.Sprintf("browser resize %dx%d", b.width, b.height)
		return b.size(ctx)
	case "reset":
		return b.reset(ctx)
	}
	return nil
}

// enter puts text into a control: typed where the control takes typing, set
// where it has a picker, and the path of a file for a file field.
func (b *browser) enter(ctx context.Context, a BrowserAction, d *done, call func(string, map[string]any, any) error) error {
	var got *struct {
		Name, How string
		OK        bool
	}
	if err := b.evaluate(ctx, fmt.Sprintf("edit(%d)", a.Ref), &got); err != nil {
		return err
	}
	if got == nil {
		return errNoControl
	}
	d.shown = fmt.Sprintf("browser type %q into [%d] %q", a.Text, a.Ref, got.Name)
	switch got.How {
	case "locked":
		return errors.New("the control is disabled or read only")
	case "none":
		return errors.New("the control takes no text; click it")
	case "select":
		return errors.New("the control is a list of options; use select")
	case "value":
		if err := b.evaluate(ctx, fmt.Sprintf("value(%d,%s)", a.Ref, quoteJS(a.Text)), &got); err != nil {
			return err
		}
		if got == nil {
			return errNoControl
		}
		if !got.OK {
			b.note("the control did not take the text as it is; a date is written like 2026-01-31, a time like 13:05")
		}
	case "file":
		p := a.Text
		if !strings.HasPrefix(p, "/") {
			p = WorkDir + "/" + p
		}
		var element struct {
			Result struct {
				ObjectID string `json:"objectId"`
			} `json:"result"`
		}
		if err := call("Runtime.evaluate", map[string]any{"expression": strings.TrimSpace(pageScript) + fmt.Sprintf(".element(%d)", a.Ref)}, &element); err != nil {
			return err
		}
		if err := call("DOM.setFileInputFiles", map[string]any{"files": []string{p}, "objectId": element.Result.ObjectID}, nil); err != nil {
			return errors.New("the file field did not take " + p)
		}
	default:
		if a.Text != "" {
			return call("Input.insertText", map[string]any{"text": a.Text}, nil)
		}
		for _, kind := range []string{"rawKeyDown", "keyUp"} {
			if err := call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": "Backspace", "code": "Backspace", "windowsVirtualKeyCode": 8}, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func quoteJS(s string) string { b, _ := json.Marshal(s); return string(b) }

// look is what the page shows now, after what went wrong since the step
// before.
func (b *browser) look(ctx context.Context) (string, error) {
	var p struct {
		URL, Title, Text              string
		Width, Height, PageWidth, All int
		Frames                        int
		Viewport                      bool
		Controls                      []string
	}
	err := b.evaluate(ctx, "look()", &p)
	var s strings.Builder
	b.mu.Lock()
	fresh := slices.Clone(b.problems[b.told:])
	notes := b.notes
	b.told, b.notes = len(b.problems), nil
	b.mu.Unlock()
	if err == nil {
		fmt.Fprintf(&s, "URL: %s\nTitle: %s\nWindow: %dx%d", p.URL, p.Title, p.Width, p.Height)
		if p.PageWidth > p.Width+1 {
			fmt.Fprintf(&s, " (the page is %d wide and scrolls sideways)", p.PageWidth)
		}
		if p.Width < narrowWidth && !p.Viewport {
			s.WriteString(" (the page has no viewport meta tag: a phone lays it out for a wide screen)")
		}
		s.WriteString("\n")
	}
	if len(notes) > 0 {
		s.WriteString("--- notes\n" + strings.Join(notes, "\n") + "\n")
	}
	if len(fresh) > 0 {
		s.WriteString("--- errors since the last step\n" + problemText(fresh))
	}
	if err != nil {
		return s.String(), err
	}
	s.WriteString("--- text\n")
	text := clipText(p.Text, maxPageText)
	s.WriteString(text + "\n")
	if len(text) < len(p.Text) {
		s.WriteString("(the page's text goes on)\n")
	}
	s.WriteString("--- controls\n")
	used, shown := 0, 0
	for i, c := range p.Controls {
		line := fmt.Sprintf("[%d] %s\n", i+1, c)
		if used += len(line); used > maxControlText {
			break
		}
		s.WriteString(line)
		shown++
	}
	if shown < p.All {
		fmt.Fprintf(&s, "(%d more controls are not listed)\n", p.All-shown)
	}
	if p.Frames > 0 {
		fmt.Fprintf(&s, "(the content of %d frames is not listed)\n", p.Frames)
	}
	return s.String(), nil
}

// problemText lists problems, the last ones when they are many, with the
// same one in a row counted.
func problemText(all []string) string {
	var lines []string
	for i := 0; i < len(all); {
		n := 1
		for i+n < len(all) && all[i+n] == all[i] {
			n++
		}
		line := all[i] + "\n"
		if n > 1 {
			line = fmt.Sprintf("%s (%d times)\n", all[i], n)
		}
		lines = append(lines, line)
		i += n
	}
	size, from := 0, len(lines)
	for from > 0 && size+len(lines[from-1]) <= maxProblemText {
		from--
		size += len(lines[from])
	}
	out := strings.Join(lines[from:], "")
	if from > 0 {
		out = fmt.Sprintf("(%d earlier ones left out)\n", from) + out
	}
	return out
}

// allProblems is every problem since the session began.
func (b *browser) allProblems() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.told = len(b.problems)
	if len(b.problems) == 0 {
		return "no errors since the session began\n"
	}
	return problemText(b.problems)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// saveImage writes a picture below OutputDir and returns its file name: the
// name asked for, made safe, with a number when it is taken.
func (a *Attempt) saveImage(name string, png []byte) (string, error) {
	name = strings.TrimSuffix(strings.TrimSpace(filepath.Base("/"+name)), ".png")
	if name = strings.Trim(unsafeName.ReplaceAllString(name, "-"), "-"); name == "" {
		name = "screen"
	}
	name = name[:min(len(name), 80)]
	for n := 1; n < 1000; n++ {
		file := name + ".png"
		if n > 1 {
			file = fmt.Sprintf("%s-%d.png", name, n)
		}
		f, err := os.OpenFile(filepath.Join(a.OutputDir(), file), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(png)
		return file, errors.Join(err, f.Close())
	}
	return "", errors.New("too many pictures of one name")
}

type keyStroke struct {
	key, code, text string
	vk              int
}

var namedKeys = map[string]keyStroke{
	"enter": {"Enter", "Enter", "\r", 13}, "tab": {"Tab", "Tab", "", 9}, "escape": {"Escape", "Escape", "", 27}, "esc": {"Escape", "Escape", "", 27},
	"backspace": {"Backspace", "Backspace", "", 8}, "delete": {"Delete", "Delete", "", 46}, "space": {" ", "Space", " ", 32},
	"arrowup": {"ArrowUp", "ArrowUp", "", 38}, "arrowdown": {"ArrowDown", "ArrowDown", "", 40}, "arrowleft": {"ArrowLeft", "ArrowLeft", "", 37}, "arrowright": {"ArrowRight", "ArrowRight", "", 39},
	"home": {"Home", "Home", "", 36}, "end": {"End", "End", "", 35}, "pageup": {"PageUp", "PageUp", "", 33}, "pagedown": {"PageDown", "PageDown", "", 34},
}

// parseKey reads a key like Enter, a or Shift+Tab.
func parseKey(s string) (keyStroke, int, error) {
	bad := errors.New("press needs key, for example Enter, Tab, Shift+Tab, Escape, ArrowDown or one letter")
	parts, modifiers := strings.Split(strings.TrimSpace(s), "+"), 0
	for _, m := range parts[:len(parts)-1] {
		bit, ok := map[string]int{"alt": 1, "control": 2, "ctrl": 2, "meta": 4, "shift": 8}[strings.ToLower(strings.TrimSpace(m))]
		if !ok {
			return keyStroke{}, 0, bad
		}
		modifiers |= bit
	}
	name := strings.TrimSpace(parts[len(parts)-1])
	if k, ok := namedKeys[strings.ToLower(name)]; ok {
		return k, modifiers, nil
	}
	if utf8.RuneCountInString(name) != 1 {
		return keyStroke{}, 0, bad
	}
	k := keyStroke{key: name, text: name}
	switch c := strings.ToUpper(name)[0]; {
	case c >= 'A' && c <= 'Z':
		k.code, k.vk = "Key"+string(rune(c)), int(c)
	case c >= '0' && c <= '9':
		k.code, k.vk = "Digit"+string(rune(c)), int(c)
	}
	return k, modifiers, nil
}
