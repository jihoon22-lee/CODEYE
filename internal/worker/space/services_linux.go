package space

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// StartApp starts a command that keeps running and waits until readyURL
// answers. The app is stopped by its number.
func (s *Space) StartApp(ctx context.Context, command, readyURL string) (Reply, error) {
	argv, err := shell(command)
	if err != nil {
		return Reply{}, err
	}
	if err := appURL(readyURL); err != nil {
		return Reply{}, &Refusal{RefuseAddress, err.Error()}
	}
	// An app that still answers there would be taken for the new one.
	if _, err := s.answers(ctx, readyURL); err == nil {
		return Reply{}, &Refusal{RefuseAddress, "something already answers at " + readyURL + "; stop it or use another port"}
	} else if errors.Is(err, errEnded) {
		return Reply{}, err
	}
	p, err := s.start(ctx, program{kind: KindApp, purpose: "start the app", shown: command, argv: argv})
	if err != nil {
		return Reply{}, err
	}
	s.attempt.update(p.record, func(c *Command) { c.ReadyURL = readyURL })
	note, status := "", 0
	begin := time.Now()
	for status == 0 {
		code, err := s.answers(ctx, readyURL)
		// A server that is still starting may answer with an error of its
		// own for a while; an app that goes on doing so is up and broken.
		if err == nil && (code < 500 || time.Since(begin) > brokenWait) {
			status = code
			break
		}
		select {
		case <-p.exited:
			s.wait(ctx, p, settleWait)
			note = "the app ended before it answered at " + readyURL
		case <-s.gone:
			return Reply{}, errEnded
		case <-ctx.Done():
			note = "the call was given up; the app goes on starting"
		case <-time.After(200 * time.Millisecond):
			if time.Since(begin) > startWait {
				note = fmt.Sprintf("no answer at %s after %d seconds; the app goes on running", readyURL, startWait/time.Second)
			}
		}
		if note != "" {
			break
		}
	}
	if status != 0 {
		s.attempt.update(p.record, func(c *Command) { c.Ready = true })
		note = fmt.Sprintf("it answers at %s with HTTP %d", readyURL, status)
	}
	r := s.reply(p, true)
	r.Note = note
	return r, nil
}

// brokenWait is how long a starting app may answer 5xx before that counts
// as its answer.
const brokenWait = 10 * time.Second

// answers asks url once from inside the space and returns the status.
func (s *Space) answers(ctx context.Context, raw string) (int, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return 0, err
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: loopbackTLS(),
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialAny(ctx, loopbackAddrs(u), s.dial)
			}}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

// databaseScript starts a PostgreSQL and says when it answers. It starts
// empty, with its data in DATA or in the space's own /tmp, or with HELD on
// the data another one left in DATA: that one may have been killed, and the
// process its pid file names is none of this space's servers. Data it cannot
// start on is given up. Any password is accepted: the server listens on the
// inner loopback only.
const databaseScript = `set -e
data=${DATA:-$(mktemp -d /tmp/postgres.XXXXXX)}
if [ -n "$HELD" ]; then
	rm -f "$data/files/postmaster.pid"
else
	rm -rf "$data/files"
	initdb -D "$data/files" -U postgres -A trust -E UTF8 --no-locale --no-sync >/dev/null
fi
postgres -D "$data/files" -p "$PORT" -c listen_addresses=127.0.0.1 -c unix_socket_directories=/tmp -c fsync=off -c max_connections=200 &
server=$!
trap 'kill -TERM $server; wait $server' TERM INT
until pg_isready -q -h 127.0.0.1 -p "$PORT"; do
	kill -0 $server || { rm -f "$data/` + databaseHeld + `"; exit 1; }
	sleep 0.1
done
if [ -z "$HELD" ]; then
	psql -q -X -h 127.0.0.1 -p "$PORT" -U postgres -d postgres -c 'CREATE DATABASE app' >/dev/null
	: >"$data/` + databaseHeld + `"
fi
echo "$READY"
wait $server
`

const (
	databasePort  = 5432
	databaseReady = "the database answers"
	databaseWait  = 60 * time.Second
	// databaseHeld is the file that says the data beside it is whole.
	databaseHeld = "held"
)

// database is the directory a new PostgreSQL keeps its data in, "" for one
// that ends with the space, and whether another one left data there.
func (s *Space) database() (dir string, held bool) {
	if !s.stage.KeepDatabase {
		return "", false
	}
	if s.kept != nil {
		select {
		case <-s.kept.exited:
		default:
			return "", false // it is in use
		}
	}
	_, err := os.Lstat(filepath.Join(s.attempt.databaseDir(), databaseHeld))
	return insideDatabase, err == nil
}

// StartDatabase starts a PostgreSQL in the space, an empty one unless the
// stage keeps its database. The record's ReadyURL is its address.
func (s *Space) StartDatabase(ctx context.Context) (Reply, error) {
	if s.attempt.postgresDir() == "" {
		return Reply{}, &Refusal{RefuseNoDatabase, "this node has no PostgreSQL for a space"}
	}
	port := databasePort
	for ; port < databasePort+20; port++ {
		c, err := s.dial(ctx, fmt.Sprintf("127.0.0.1:%d", port))
		if errors.Is(err, errEnded) || ctx.Err() != nil {
			return Reply{}, errEnded
		}
		if err != nil {
			break // nothing there
		}
		_ = c.Close()
	}
	s.databases.Lock()
	data, held := s.database()
	purpose, holds, env := "start an empty PostgreSQL", "it is empty", []string{fmt.Sprintf("PORT=%d", port), "READY=" + databaseReady, "PATH=" + insidePostgres + "/bin:/usr/bin:/bin", "DATA=" + data}
	switch {
	case held:
		purpose, holds, env = "start PostgreSQL with the data of before", "it has the data it held before", append(env, "HELD=yes")
	case data != "":
		holds += ", and the next conversation of this stage finds what you put in it"
	}
	p, err := s.start(ctx, program{kind: KindDatabase, purpose: purpose, shown: fmt.Sprintf("postgres -p %d", port), argv: []string{"/bin/sh", "-c", databaseScript}, env: env})
	if err == nil && data != "" {
		s.kept = p
	}
	s.databases.Unlock()
	if err != nil {
		return Reply{}, err
	}
	address := fmt.Sprintf("postgresql://postgres@127.0.0.1:%d/app", port)
	note := ""
	for begin := time.Now(); note == ""; {
		if strings.Contains(p.out.start(), databaseReady) {
			s.attempt.update(p.record, func(c *Command) { c.ReadyURL, c.Ready = address, true })
			note = "it answers at " + address + " (no password, a superuser); " + holds
			break
		}
		select {
		case <-p.exited:
			s.wait(ctx, p, settleWait)
			note = "the database did not start"
			if held {
				note += " with the data it held before; start it again for an empty one"
			}
		case <-s.gone:
			return Reply{}, errEnded
		case <-ctx.Done():
			note = "the call was given up; the database goes on starting"
		case <-time.After(50 * time.Millisecond):
			if time.Since(begin) > databaseWait {
				note = "the database does not answer yet"
			}
		}
	}
	r := s.reply(p, true)
	r.Note = note
	return r, nil
}

// Load puts load on an app of the space with codeye's own load program. The
// reply's output is its LoadResult.
func (s *Space) Load(ctx context.Context, request LoadRequest) (Reply, error) {
	if err := request.check(); err != nil {
		return Reply{}, &Refusal{RefuseAddress, err.Error()}
	}
	b, err := json.Marshal(request)
	if err != nil {
		return Reply{}, err
	}
	shown := fmt.Sprintf("load %s %s, %d at a time, %d seconds", request.Method, request.URL, request.Concurrency, request.Seconds)
	if request.Requests > 0 {
		shown += fmt.Sprintf(" or %d requests", request.Requests)
	}
	p, err := s.start(ctx, program{kind: KindLoad, purpose: "measure the app under load", shown: shown, argv: []string{insideSelf, LoadCommand}, stdin: b})
	if err != nil {
		return Reply{}, err
	}
	s.wait(ctx, p, runWait)
	return s.reply(p, true), nil
}

// WriteFile makes a file in the working copy, or replaces one this analysis
// made. The working copy may hold links a command left: none is followed.
func (s *Space) WriteFile(_ context.Context, name, content string) error {
	name = strings.TrimPrefix(strings.TrimSpace(name), WorkDir+"/")
	clean := path.Clean(name)
	switch {
	case name == "" || clean == "." || strings.ContainsAny(name, "\x00\\") || !filepath.IsLocal(filepath.FromSlash(clean)) || strings.HasSuffix(name, "/"):
		return &Refusal{RefusePath, "the path has to lie in the project's directory, for example tests/test_new.py"}
	case clean == ".git" || strings.HasPrefix(clean, ".git/"):
		return &Refusal{RefusePath, "the repository's own data is not written"}
	case s.attempt.cfg.Original != nil && s.attempt.cfg.Original(clean):
		return &Refusal{RefuseOriginal, clean + " belongs to the project; make a new file"}
	case len(content) > MaxWriteBytes:
		return &Refusal{RefuseContent, fmt.Sprintf("a file has at most %d bytes", MaxWriteBytes)}
	}
	root, err := os.OpenRoot(s.attempt.cfg.Workspace)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := path.Dir(clean)
	for d := dir; d != "."; d = path.Dir(d) {
		if st, err := root.Lstat(filepath.FromSlash(d)); err == nil && !st.IsDir() {
			return &Refusal{RefusePath, d + " is not a directory"}
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return &Refusal{RefusePath, d + " cannot be opened"}
		}
	}
	native := filepath.FromSlash(clean)
	st, err := root.Lstat(native)
	switch {
	case err == nil && st.IsDir():
		return &Refusal{RefusePath, clean + " is a directory"}
	case err == nil && s.attempt.cfg.Original == nil:
		return &Refusal{RefuseOriginal, clean + " exists"}
	case err == nil:
		err = root.Remove(native)
	case errors.Is(err, fs.ErrNotExist):
		err = root.MkdirAll(filepath.FromSlash(dir), 0o755)
	}
	if err != nil {
		return &Refusal{RefusePath, clean + " cannot be written"}
	}
	mode := fs.FileMode(0o644)
	if strings.HasPrefix(content, "#!") {
		mode = 0o755
	}
	f, err := root.OpenFile(native, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return &Refusal{RefusePath, clean + " cannot be written"}
	}
	_, werr := f.WriteString(content)
	if err := errors.Join(werr, f.Close()); err != nil {
		return &Refusal{RefusePath, clean + " was not written whole"}
	}
	return nil
}
