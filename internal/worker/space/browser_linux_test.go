package space

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The protocol client pairs answers with calls, passes events on and gives
// every waiting call an error when the browser ends.
func TestCDPPairsAnswersWithCalls(t *testing.T) {
	fromBrowser, answers := io.Pipe()
	commands, toBrowser := io.Pipe()
	events := make(chan string, 4)
	c := newCDP(fromBrowser, toBrowser, func(session, method string, params json.RawMessage) { events <- session + method + string(params) })
	seen := make(chan map[string]any, 8)
	go func() {
		d := json.NewDecoder(&withoutNUL{commands})
		for {
			var m map[string]any
			if d.Decode(&m) != nil {
				return
			}
			seen <- m
		}
	}()
	first, second := c.send("S", "A.one", map[string]any{"x": 1}), c.send("", "A.two", nil)
	one, two := <-seen, <-seen
	if one["sessionId"] != "S" || one["method"] != "A.one" || two["sessionId"] != nil {
		t.Errorf("%v %v", one, two)
	}
	big := strings.Repeat("z", 300<<10)
	go io.WriteString(answers, `{"id":2,"error":{"message":"no"}}`+"\x00"+`{"method":"E.x","sessionId":"S","params":{"a":1}}`+"\x00not json\x00"+`{"id":1,"result":{"v":"`+big+`"}}`+"\x00")
	var got struct{ V string }
	if err := first(t.Context(), &got); err != nil || got.V != big {
		t.Errorf("%d bytes %v", len(got.V), err)
	}
	if err := second(t.Context(), nil); err == nil || err.Error() != "A.two: no" {
		t.Errorf("%v", err)
	}
	if e := <-events; e != `SE.x{"a":1}` {
		t.Errorf("%s", e)
	}
	third := c.send("", "A.three", nil)
	answers.Close()
	if err := third(t.Context(), nil); !errors.Is(err, errBrowserGone) {
		t.Errorf("%v", err)
	}
}

type withoutNUL struct{ r io.Reader }

func (w *withoutNUL) Read(b []byte) (int, error) {
	n, err := w.r.Read(b)
	copy(b, bytes.ReplaceAll(b[:n], []byte{0}, []byte{' '}))
	return n, err
}

func TestBrowserActionsAreCheckedFirst(t *testing.T) {
	for want, all := range map[string][]BrowserAction{
		"": {{Action: "look"}, {Action: "open", URL: "http://localhost:3000/a"}, {Action: "open", URL: "https://127.0.0.1:8443/"}, {Action: "open", URL: "file:///work/index.html"}, {Action: "press", Key: "Shift+Tab"},
			{Action: "press", Key: "a"}, {Action: "resize", Width: 390}, {Action: "type", Ref: 1}, {Action: "screenshot"}},
		"open needs":    {{Action: "open"}, {Action: "open", URL: "https://example.com/"}, {Action: "open", URL: "file:///etc/passwd"}, {Action: "open", URL: "file:///work/../etc/passwd"}, {Action: "open", URL: "javascript:alert(1)"}, {Action: "open", URL: "chrome://version"}},
		"needs ref":     {{Action: "click"}, {Action: "type", Text: "x"}, {Action: "select", Ref: -1}},
		"needs text":    {{Action: "select", Ref: 1}},
		"needs key":     {{Action: "press"}, {Action: "press", Key: "Hyper+a"}, {Action: "press", Key: "Enterr"}, {Action: "press", Key: "+"}},
		"needs width":   {{Action: "resize"}, {Action: "resize", Width: 5000}},
		"action is one": {{Action: "scroll"}, {}},
	} {
		for _, a := range all {
			if err := a.check(); want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("%+v: %v, want %q", a, err, want)
			}
		}
	}
}

// The finder takes the program itself, not a launcher that needs the snap
// service, and shows only its own directory (TC-1678).
func TestBrowserIsFoundInPathAndCaches(t *testing.T) {
	packaged := packagedBrowsers
	defer func() { packagedBrowsers = packaged }()
	elf := "\x7fELF"
	for _, c := range []struct {
		name      string
		make      func(n node) (set, path string)
		want, dir string
	}{
		{name: "nothing", make: func(n node) (string, string) { return "", n.home + "/bin" }},
		{name: "the operator's", make: func(n node) (string, string) {
			n.file("path/chromium", elf, 0o755)
			return n.file("srv/browser/chrome", elf, 0o755), n.home + "/path"
		}, want: "srv/browser/chrome", dir: "srv/browser"},
		{name: "the operator's is broken", make: func(n node) (string, string) {
			n.file("srv/path/chromium", elf, 0o755)
			return n.home + "/missing", n.home + "/srv/path"
		}},
		{name: "a script beside the program", make: func(n node) (string, string) {
			n.file("srv/chrome/chrome", elf, 0o755)
			n.file("srv/chrome/google-chrome", "#!/bin/bash\nexec \"$HERE/chrome\"\n", 0o755)
			n.link("srv/bin/google-chrome", n.home+"/srv/chrome/google-chrome")
			return "", n.home + "/srv/bin"
		}, want: "srv/chrome/chrome", dir: "srv/chrome"},
		{name: "a snap's launcher", make: func(n node) (string, string) {
			n.file("srv/bin/chromium-browser", "#!/bin/sh\nexec /snap/bin/chromium \"$@\"\n", 0o755)
			n.file("srv/snap", elf, 0o755)
			n.link("srv/bin/chromium", n.home+"/srv/snap")
			n.file(".cache/ms-playwright/chromium-999/chrome-linux64/chrome", elf, 0o755)
			n.file(".cache/ms-playwright/chromium-1234/chrome-linux64/chrome", elf, 0o755)
			n.file(".cache/ms-playwright/chromium_headless_shell-1300/chrome-headless-shell-linux64/chrome-headless-shell", elf, 0o755)
			return "", n.home + "/srv/bin"
		}, want: ".cache/ms-playwright/chromium-1234/chrome-linux64/chrome", dir: ".cache/ms-playwright/chromium-1234/chrome-linux64"},
		{name: "the distribution's place", make: func(n node) (string, string) {
			n.file("srv/packaged/chromium", elf, 0o755)
			n.file(".cache/ms-playwright/chromium-1234/chrome-linux64/chrome", elf, 0o755)
			return "", ""
		}, want: "srv/packaged/chromium", dir: "srv/packaged"},
		{name: "puppeteer's newest", make: func(n node) (string, string) {
			n.file(".cache/puppeteer/chrome/linux-99.0.1/chrome-linux64/chrome", elf, 0o755)
			n.file(".cache/puppeteer/chrome/linux-131.0.6778.85/chrome-linux64/chrome", elf, 0o755)
			return "", ""
		}, want: ".cache/puppeteer/chrome/linux-131.0.6778.85/chrome-linux64/chrome", dir: ".cache/puppeteer/chrome/linux-131.0.6778.85/chrome-linux64"},
		{name: "only the headless shell", make: func(n node) (string, string) {
			n.file(".cache/ms-playwright/chromium_headless_shell-1300/chrome-headless-shell-linux64/chrome-headless-shell", elf, 0o755)
			return "", ""
		}, want: ".cache/ms-playwright/chromium_headless_shell-1300/chrome-headless-shell-linux64/chrome-headless-shell", dir: ".cache/ms-playwright/chromium_headless_shell-1300/chrome-headless-shell-linux64"},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := newNode(t)
			packagedBrowsers = []string{n.home + "/srv/packaged/chromium"}
			set, path := c.make(n)
			f := newBrowserFinder(set, path, n.home, newSight(n.home, nil))
			want, dir := "", ""
			if c.want != "" {
				want, dir = filepath.Join(n.home, c.want), filepath.Join(n.home, c.dir)
			}
			if f.executable != want || f.dir != dir || (want == "") != (f.missing != "") {
				t.Errorf("%+v, want %s", f, want)
			}
		})
	}
}

func TestPicturesKeepTheirNames(t *testing.T) {
	a, err := NewAttempt(Config{Self: "/x", Workspace: "/w", Dir: filepath.Join(t.TempDir(), "a")})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"orders-after-double-click", "orders-after-double-click.png"}, {"orders-after-double-click.png", "orders-after-double-click-2.png"}, {"../../etc/x y", "x-y.png"}, {"", "screen.png"}, {"주문 목록", "screen-2.png"}, {strings.Repeat("a", 300), strings.Repeat("a", 80) + ".png"}} {
		if got, err := a.saveImage(c[0], []byte("p")); err != nil || got != c[1] {
			t.Errorf("%.20s: %s %v", c[0], got, err)
		}
	}
}

const shopPage = `<!doctype html><html lang="ko"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>주문</title></head><body>
<h1>주문하기</h1>
<form id="f"><label>이름 <input name="who" required></label><label>비밀번호 <input type="password" name="pw"></label>
<label>날짜 <input type="date" name="day"></label><label>크기 <select name="size"><option value="s">작게</option><option value="l">크게</option></select></label>
<label><input type="checkbox" name="gift"> 선물</label><input type="file" name="note"><button>주문</button></form>
<a href="/next">다음 쪽</a> <a href="/popup" target="_blank">새 창</a> <button id="bad">오류</button> <button id="ask">확인</button> <button disabled>잠김</button>
<div id="host"></div><p id="out">아직 없음</p><div style="width:700px">넓은 표</div>
<script>
let n = 0;
f.onsubmit = async (e) => {
  e.preventDefault();
  const r = await fetch('/order', {method: 'POST', body: [who.value, pw.value.length, day.value, size.value, gift.checked, note.files.length].join()});
  // A later response can finish before this body. Count completed orders.
  const body = await r.text();
  n++;
  out.textContent = '주문 ' + n + ': ' + body;
};
const [who, pw, day, size, gift, note] = f.elements;
bad.onclick = () => { fetch('/missing'); console.error('나쁜 일', 7); setTimeout(() => { throw new Error('boom'); }); };
ask.onclick = () => { out.textContent = confirm('지울까요?') ? '지움' : '취소'; document.cookie = 'seen=1'; };
host.attachShadow({mode: 'open'}).innerHTML = '<button onclick="document.getElementById(\'out\').textContent=\'그림자\'">안쪽</button>';
if (document.cookie) out.textContent = '쿠키 ' + document.cookie;
</script></body></html>`

const shopServer = `import http.server, itertools, time
orders = itertools.count(1)
class H(http.server.BaseHTTPRequestHandler):
    def out(self, code, body, kind='text/html; charset=utf-8'):
        b = body.encode(); self.send_response(code); self.send_header('Content-Type', kind); self.send_header('Content-Length', str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self):
        page = {'/': open('/work/shop.html').read(), '/next': '<title>next</title><p>second page</p>', '/hang': '<button onclick="while (true);">go</button>', '/popup': '<title>popup</title><p>a window</p>'}.get(self.path)
        self.out(200, page) if page else self.out(404, 'no')
    def do_POST(self):
        body = self.rfile.read(int(self.headers['Content-Length']))
        # Split one reply so the two fast clicks can finish in reverse order.
        if next(orders) == 2:
            self.send_response(200)
            self.send_header('Content-Type', 'text/plain')
            self.send_header('X-Content-Type-Options', 'nosniff')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body[:1])
            self.wfile.flush()
            time.sleep(0.6)
            self.wfile.write(body[1:])
        else:
            time.sleep(0.2)
            self.out(200, body.decode(), 'text/plain')
    def log_message(self, *a): pass
http.server.ThreadingHTTPServer(('127.0.0.1', 8000), H).serve_forever()
`

// A user's way through an app: read the page, fill a form, see what it did,
// what went wrong, and start over logged out (TC-1678).
func TestBrowserUsesAnApp(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	needSpace(t)
	browsers := map[string]string{"": ""}
	if home, err := os.UserHomeDir(); err == nil {
		// Playwright's stripped build answers to the same steps.
		if found, _ := filepath.Glob(home + "/.cache/ms-playwright/chromium_headless_shell-*/chrome-*/*headless*shell"); len(found) > 0 {
			browsers["headless shell"] = found[len(found)-1]
		}
	}
	for name, set := range browsers {
		t.Run(name, func(t *testing.T) { t.Parallel(); useShop(t, set) })
	}
}

// slowBrowser speaks the debugging pipe: it takes its time for the first
// answer, as a browser does that comes up on a loaded machine.
const slowBrowser = `#!/usr/bin/env python3
import json, os, time
time.sleep(1.5)
seen = b''
while True:
    part = os.read(3, 65536)
    if not part: break
    *whole, seen = (seen + part).split(b'\0')
    for m in whole:
        os.write(4, json.dumps({'id': json.loads(m)['id'], 'result': {'browserContextId': 'c', 'targetId': 't', 'sessionId': 's'}}).encode() + b'\0')
`

// A browser that comes up slower than a running one answers is waited for
// (TC-1811).
func TestSlowBrowserIsWaitedFor(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	needSpace(t)
	b := newBench(t, nil)
	if err := os.WriteFile(filepath.Join(b.work, "slow"), []byte(slowBrowser), 0o700); err != nil {
		t.Fatal(err)
	}
	s := b.open(Stage{ID: "qa"})
	s.find.executable, s.answerWait = WorkDir+"/slow", time.Second
	got, err := s.startBrowser(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.session() != "s" || got.conn.wait != time.Second {
		t.Errorf("page %q, %s for an answer", got.session(), got.conn.wait)
	}
}

func useShop(t *testing.T, set string) {
	b := newBench(t, func(c *Config) { c.Browser = set })
	for p, body := range map[string]string{"shop.html": shopPage, "server.py": shopServer, "note.txt": "x"} {
		if err := os.WriteFile(filepath.Join(b.work, p), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := b.open(Stage{ID: "qa"})
	if !s.Offers().Browser {
		t.Skipf("no browser: %s", s.find.missing)
	}
	if r, err := s.StartApp(t.Context(), "exec python3 server.py", "http://127.0.0.1:8000/"); err != nil || !r.Command.Ready {
		t.Fatalf("%+v %v", r, err)
	}
	last := ""
	do := func(a BrowserAction) Reply {
		t.Helper()
		r, err := s.Browser(t.Context(), a)
		if err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
		last = r.Output
		return r
	}
	// ref is the number of the first control whose line matches.
	ref := func(what string) int {
		t.Helper()
		m := regexp.MustCompile(`(?m)^\[(\d+)\] .*` + what).FindStringSubmatch(last)
		if m == nil {
			t.Fatalf("no control %s in\n%s", what, last)
		}
		n := 0
		for _, c := range m[1] {
			n = n*10 + int(c-'0')
		}
		return n
	}
	holds := func(what ...string) {
		t.Helper()
		for _, w := range what {
			if !strings.Contains(last, w) {
				t.Errorf("no %q in\n%s", w, last)
			}
		}
	}
	r := do(BrowserAction{Action: "open", URL: "http://127.0.0.1:8000/"})
	if c := r.Command; c.ID != "C2" || c.Kind != KindBrowser || c.State != StateExited || c.EndedAt == nil || c.Command != "browser open http://127.0.0.1:8000/" || c.OutputBytes == 0 {
		t.Errorf("%+v", c)
	}
	holds("Title: 주문\n", "Window: 1280x900\n", "주문하기", "아직 없음", `input:text "이름" = "" (not accepted:`, `select "크기" = "작게" options: 작게 | 크게`, `button "잠김" (disabled)`, `a "다음 쪽" -> /next`, `button "안쪽"`)
	if strings.Contains(last, "--- errors") {
		t.Errorf("errors on a clean page:\n%s", last)
	}

	do(BrowserAction{Action: "type", Ref: ref(`"이름"`), Text: "김 & <b>"})
	holds(`"이름" = "김 & <b>"`, "(focused)")
	do(BrowserAction{Action: "type", Ref: ref(`"이름"`), Text: "이순신"})
	r = do(BrowserAction{Action: "type", Ref: ref(`"비밀번호"`), Text: "open sesame"})
	holds(`input:password "비밀번호" = 11 characters`)
	if r.Command.Command != `browser type "open sesame" into [2] "비밀번호"` {
		t.Errorf("%s", r.Command.Command)
	}
	do(BrowserAction{Action: "type", Ref: ref(`"날짜"`), Text: "2026-01-31"})
	holds(`"날짜" = "2026-01-31"`)
	do(BrowserAction{Action: "select", Ref: ref(`"크기"`), Text: "크게"})
	holds(`"크기" = "크게"`)
	do(BrowserAction{Action: "click", Ref: ref(`"선물"`)})
	holds(`"선물" = on`)
	do(BrowserAction{Action: "type", Ref: ref(`input:file`), Text: "note.txt"})
	do(BrowserAction{Action: "click", Ref: ref(`button "주문"`)})
	holds("주문 1: 이순신,11,2026-01-31,l,true,1")
	r = do(BrowserAction{Action: "click", Ref: ref(`button "주문"`), Times: 2})
	holds("주문 3: ")
	if !strings.HasSuffix(r.Command.Command, `"주문" 2 times`) {
		t.Errorf("%s", r.Command.Command)
	}
	do(BrowserAction{Action: "type", Ref: ref(`"이름"`), Text: ""})
	do(BrowserAction{Action: "press", Key: "Enter"})
	holds("주문 3: ", "(not accepted:")

	do(BrowserAction{Action: "click", Ref: ref(`"오류"`)})
	do(BrowserAction{Action: "look"})
	do(BrowserAction{Action: "errors"})
	holds("console error: 나쁜 일 7", "script error: Error: boom", "HTTP 404: GET http://127.0.0.1:8000/missing")
	do(BrowserAction{Action: "look"})
	if strings.Contains(last, "--- errors") {
		t.Errorf("errors are told twice:\n%s", last)
	}
	do(BrowserAction{Action: "click", Ref: ref(`"확인"`)})
	holds("지움", `the page showed a dialog (confirm): "지울까요?"`)
	do(BrowserAction{Action: "click", Ref: ref(`"안쪽"`)})
	holds("그림자")

	r = do(BrowserAction{Action: "click", Ref: 999})
	if r.Command.State != StateNotStarted || r.Command.Finished() {
		t.Errorf("%+v", r.Command)
	}
	holds("no such control", "--- controls")
	r = do(BrowserAction{Action: "select", Ref: ref(`"크기"`), Text: "보통"})
	holds("no such option", "작게 | 크게")

	if r = do(BrowserAction{Action: "resize", Width: 400}); r.Command.Command != "browser resize 400x900" {
		t.Errorf("%s", r.Command.Command)
	}
	do(BrowserAction{Action: "resize", Width: 390, Height: 844})
	holds("Window: 390x844 (the page is ")
	r = do(BrowserAction{Action: "screenshot", Name: "orders narrow"})
	holds("saved orders-narrow.png\n", "--- text")
	if img, err := png.DecodeConfig(bytes.NewReader(r.Image)); err != nil || img.Width != 390 || img.Height != 844 || r.Command.Image != "orders-narrow.png" {
		t.Errorf("%+v %v %s", img, err, r.Command.Image)
	}
	if saved, err := os.ReadFile(filepath.Join(b.OutputDir(), "orders-narrow.png")); err != nil || !bytes.Equal(saved, r.Image) {
		t.Errorf("the saved picture: %v", err)
	}

	do(BrowserAction{Action: "click", Ref: ref(`"다음 쪽"`)})
	holds("second page", "Title: next", "no viewport meta tag")
	do(BrowserAction{Action: "back"})
	holds("주문하기", "쿠키 seen=1")
	if strings.Contains(last, "--- errors") {
		t.Errorf("going back tells old errors again:\n%s", last)
	}
	do(BrowserAction{Action: "click", Ref: ref(`"새 창"`)})
	holds("a window", "opened a new window")
	do(BrowserAction{Action: "reset"})
	do(BrowserAction{Action: "look"})
	holds("URL: about:blank")
	do(BrowserAction{Action: "open", URL: "http://localhost:8000/"})
	holds("아직 없음")
	do(BrowserAction{Action: "open", URL: "http://127.0.0.1:9/"})
	holds("did not open: net::ERR_")
	do(BrowserAction{Action: "open", URL: "file:///work/note.txt"})
	holds("--- text\nx\n")

	// A page whose script does not let go is what the app does, not a step
	// that failed.
	do(BrowserAction{Action: "open", URL: "http://127.0.0.1:8000/hang"})
	s.page.conn.wait = 2 * time.Second
	r = do(BrowserAction{Action: "click", Ref: ref("button")})
	holds("the page hangs: it did not answer for 2s")
	if r.Command.State != StateExited {
		t.Errorf("%+v", r.Command)
	}
	s.page.conn.wait = cdpWait
	do(BrowserAction{Action: "reset"})
	do(BrowserAction{Action: "open", URL: "http://127.0.0.1:8000/next"})
	holds("second page")

	// The browser ends: the next step says so and goes on with a new one.
	gone := s.page.conn.gone
	sh(t, s, "pkill -9 -f '[u]ser-data-dir'")
	select {
	case <-gone:
	case <-time.After(cdpWait):
		t.Fatal("the browser connection did not close")
	}
	r = do(BrowserAction{Action: "open", URL: "http://127.0.0.1:8000/"})
	if !strings.Contains(r.Note, "started again") {
		t.Errorf("%q", r.Note)
	}
	holds("주문하기")
	begin := time.Now()
	s.Close()
	if took := time.Since(begin); took > 6*time.Second {
		t.Errorf("the close took %s", took)
	}
	if _, err := s.Browser(context.Background(), BrowserAction{Action: "look"}); RefusalCode(err) != RefuseEnded {
		t.Errorf("%v", err)
	}
}
