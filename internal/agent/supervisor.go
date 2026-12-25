package agent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// workerProc is one supervised worker process.
type workerProc struct {
	id         string
	dir        string
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	conn       *workerproto.Conn
	ident      procid.Identity
	exited     chan struct{}
	outputDone chan struct{} // all messages read and the ordered uplink drained
	stderr     *ringBuffer
	// release is the idempotent platform hook (Windows: close the worker Job).
	release func()
	// testTemp is the worker's short temp root for test commands
	// (workerTestTemp); it goes with dir.
	testTemp string

	// Orders job delivery with controls that apply to the current job.
	// Take this before Agent.mu, never while holding it.
	delivery sync.Mutex

	// guarded by Agent.mu
	state      string
	handlers   []workerproto.HandlerInfo
	registered bool // seen in a successful node heartbeat
	draining   bool
	att        *activeAttempt
	completing chan struct{} // final reply is being committed for att
	claimSeq   int64
	claimKey   string // reused until a definitive claim answer
	// claimInFlight is set from the start of a claim until its answer is
	// handled (lease installed or refused). A heartbeat answered meanwhile
	// still saw the worker idle; it must not arm a second claim, which would
	// either lease a second job to the worker or replay the first lease twice.
	claimInFlight bool
	// An acknowledged cancel can arrive before this worker sees its lease.
	cancelBeforeDispatch string // attempt ID, only for the outstanding claim

	uplink chan any // event/artifact/complete, served in order off the reader
}

// activeAttempt is the attempt a worker currently executes.
type activeAttempt struct {
	lease nodeproto.Lease
	job   nodeproto.Job

	mu          sync.Mutex
	artifactIDs map[string]string // client artifact id → server artifact id
	lastRenew   time.Time         // monotonic, last successful renewal (or claim send)
	cancelSent  bool
	stale       bool
	stopWatch   context.CancelFunc
}

func (a *activeAttempt) isStale() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stale
}

// ringBuffer keeps the last n bytes of worker stderr (never parsed).
type ringBuffer struct {
	mu  sync.Mutex
	n   int
	buf []byte
}

func (r *ringBuffer) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
	if len(r.buf) > r.n {
		r.buf = append([]byte(nil), r.buf[len(r.buf)-r.n:]...)
	}
	return len(p), nil
}

func (r *ringBuffer) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.buf)
}

// workerEnv is the complete worker environment (contract §6.1): nothing is
// inherited, so no node secret, DSN or token can reach the worker.
func (ag *Agent) workerEnv(dir string) []string {
	tmp := filepath.Join(dir, "tmp")
	env := []string{"HOME=" + filepath.Join(dir, "home"), "TMPDIR=" + tmp, "TMP=" + tmp, "TEMP=" + tmp, "LANG=C.UTF-8", "PATH=" + ag.cfg.ToolPath}
	return platformEnv(env)
}

// testTempDir holds the workers' short temp roots for test commands. The
// executor makes each command's home and temp below one of them, and tests
// put UNIX sockets there: a socket path holds at most 107 bytes, too few
// below workers/<id>/scratch/<attempt>/tests/<task>. "" when it cannot be
// made; the worker then uses its task scratch.
const testTempDir = "t"

func (ag *Agent) workerTestTemp() string {
	parent := filepath.Join(ag.cfg.StateDir, testTempDir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return ""
	}
	// Four random characters keep the root short; a name in use is
	// another worker's, so draw again.
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	for range 32 {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return ""
		}
		for i := range b {
			b[i] = letters[int(b[i])%len(letters)]
		}
		dir := filepath.Join(parent, string(b[:]))
		if err := os.Mkdir(dir, 0o700); err == nil {
			return dir
		} else if !errors.Is(err, fs.ErrExist) {
			return ""
		}
	}
	return ""
}

// removeDirs removes the worker's directories once nothing in them needs
// keeping.
func (w *workerProc) removeDirs() {
	_ = os.RemoveAll(w.dir)
	if w.testTemp != "" {
		_ = os.RemoveAll(w.testTemp)
	}
}

// startWorker returns a stable reason on failure. Do not log errors from
// exec, the file system or the protocol: they can include paths or data.
// Journal the process identity before sending hello.
func (ag *Agent) startWorker(ctx context.Context, id string) (*workerProc, string) {
	if ctx.Err() != nil {
		return nil, "cancelled"
	}
	dir := filepath.Join(ag.cfg.StateDir, "workers", id)
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return nil, "worker_directory"
	}
	err := os.Mkdir(dir, 0700)
	created := err == nil
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, "worker_directory"
	}
	started := false
	var testTemp string
	var exited <-chan struct{}
	defer func() {
		if started {
			return
		}
		if exited != nil {
			select {
			case <-exited:
			default:
				return // Retain the state of a worker whose exit is uncertain.
			}
		}
		// No attempt has been assigned. Remove only empty directories
		// created by this start, keeping existing or unexpected files.
		if testTemp != "" {
			_ = os.Remove(testTemp)
		}
		if created {
			for _, name := range []string{"scratch", "tmp", "home", ""} {
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
	}()
	for _, name := range []string{"home", "tmp", "scratch"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0700); err != nil {
			return nil, "worker_directory"
		}
	}
	testTemp = ag.workerTestTemp()
	argv := ag.cfg.WorkerCommand
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = ag.workerEnv(dir) // non-nil: never inherit
	// Wait closes a StdoutPipe when the process exits, even if the reader
	// has yet to consume a final journal or completion message. Own the
	// read end so that reaping the process and reading EOF are independent.
	stdout, output, err := os.Pipe()
	if err != nil {
		return nil, "stdout_pipe"
	}
	cmd.Stdout = output
	cmd.WaitDelay = workerExitGrace // bound the stderr copy if a descendant holds it open
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = output.Close()
		_ = stdout.Close()
		return nil, "stdin_pipe"
	}
	w := &workerProc{id: id, dir: dir, testTemp: testTemp, cmd: cmd, stdin: stdin, exited: make(chan struct{}), stderr: &ringBuffer{n: 64 << 10}, state: nodeproto.WorkerStarting, uplink: make(chan any, 64)}
	cmd.Stderr = w.stderr
	release, err := ag.spawner.start(cmd)
	_ = output.Close()
	if err != nil {
		release()
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, "spawn"
	}
	exited = w.exited
	w.release = release
	pid := cmd.Process.Pid
	w.ident = procid.Identity{PID: pid, PGID: pid}
	if id, err := procid.Read(pid); err == nil {
		w.ident = id
	}
	journalErr := ag.journal.Append(Record{Kind: RecWorkerStarted, WorkerID: id, PID: pid, StartTime: w.ident.StartTime, PGID: w.ident.PGID})
	// Exactly one Wait goroutine per worker; it releases platform resources.
	go func() {
		defer w.release()
		err := cmd.Wait()
		exit := "exited"
		if err != nil {
			exit = err.Error()
		}
		_ = ag.journal.Append(Record{Kind: RecWorkerExited, WorkerID: id, PID: pid, StartTime: w.ident.StartTime, Exit: exit})
		close(w.exited)
	}()
	if journalErr != nil {
		// Never hand a job to an unjournaled worker.
		_ = stdout.Close()
		ag.killWorker(w)
		return nil, "journal_write"
	}
	w.conn = workerproto.NewConn(stdout, stdin)
	w.conn.Transcript = ag.cfg.Transcript
	w.conn.Start()
	go w.closeOutput(stdout)
	hello := &workerproto.Hello{ModelExecutable: ag.cfg.ModelExecutable, AnalyzerSlots: ag.cfg.AnalyzerSlots, ModelName: ag.cfg.ModelName, ModelCredentialFile: ag.cfg.ModelCredentialFile, ModelTimeoutSeconds: int(ag.cfg.ModelTimeout / time.Second), Protocol: workerproto.Protocol, WorkerID: id, DataRoot: ag.dataRoot(), ScratchRoot: filepath.Join(dir, "scratch"), Limits: ag.cfg.Limits, GitExecutable: ag.cfg.GitExecutable, GitCredentialFile: ag.cfg.GitCredentialFile, GoExecutable: ag.cfg.GoExecutable, GoModCache: ag.cfg.GoModCache, GoBuildCacheRoot: ag.goBuildCacheRoot(), ReclaimCache: ag.cfg.GoBuildCache, AnalyzerTools: ag.cfg.AnalyzerTools, ToolPath: ag.cfg.ToolPath, LeaseMarginSeconds: int(ag.leaseMargin() / time.Second)}
	hello.ModelEffort = ag.cfg.ModelEffort
	hello.ModelOpenCodeLogin, hello.ModelOpenCodeDataDir, hello.ModelOpenCodeHome = ag.cfg.ModelOpenCodeLogin, ag.cfg.ModelOpenCodeDataDir, ag.cfg.ModelOpenCodeHome
	hello.ModelConfigFile, hello.ModelSettings = ag.cfg.ModelConfigFile, ag.cfg.ModelSettings
	hello.AdvertiseWithoutBaseline = ag.cfg.AdvertiseWithoutBaseline
	hello.Offline, hello.CABundle = ag.cfg.Offline, ag.cfg.CABundle
	hello.TestPackageManagers = packageManagers(map[string]string{"npm": ag.cfg.PackageManagers["npm"], "python": ag.cfg.PackageManagers["python"]})
	hello.Tests = ag.cfg.Tests
	hello.BrowserExecutable = ag.cfg.BrowserExecutable
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		hello.AccountHome = home
	}
	hello.JavaClasspathCatalog = ag.cfg.JavaClasspathCatalog
	hello.Dependencies = ag.dependencies()
	hello.TestTempRoot = testTemp
	if why := ag.handshake(ctx, w, hello, 60*time.Second); why != "" {
		// No readWorker will consume the queue. Unblock both a pending
		// read and a reader waiting to deliver a message to a full queue.
		_ = stdout.Close()
		go func() {
			for range w.conn.Incoming() {
			}
		}()
		ag.killWorker(w)
		return nil, why
	}
	w.state = nodeproto.WorkerIdle
	started = true
	w.outputDone = make(chan struct{})
	go ag.serveUplink(w)
	go ag.readWorker(w)
	return w, ""
}

// The same deadline covers both directions. A worker that never reads
// hello can fill the pipe before a toolchain probe even starts. On failure
// the caller closes stdin and terminates the verified worker.
func (ag *Agent) handshake(ctx context.Context, w *workerProc, hello *workerproto.Hello, limit time.Duration) string {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	written := make(chan error, 1)
	go func() { written <- w.conn.Send(hello) }()
	select {
	case err := <-written:
		if err != nil {
			return "hello_write"
		}
	case <-timer.C:
		return "hello_timeout"
	case <-ctx.Done():
		return "cancelled"
	}
	for {
		select {
		case m, ok := <-w.conn.Incoming():
			if !ok {
				if errors.Is(w.conn.Err(), workerproto.ErrProtocol) {
					return "ready_protocol"
				}
				return "ready_stream_closed"
			}
			if l, isLog := m.(*workerproto.Log); isLog {
				ag.log("warn", "worker_log", "worker_id", w.id, "worker_code", l.Code, "detail", l.Message)
				continue
			}
			r, isReady := m.(*workerproto.Ready)
			if !isReady || r.Protocol != workerproto.Protocol {
				return "ready_protocol"
			}
			if ctx.Err() != nil {
				return "cancelled"
			}
			w.handlers = r.Handlers
			return ""
		case <-timer.C:
			return "ready_timeout"
		case <-ctx.Done():
			return "cancelled"
		}
	}
}

const workerExitGrace = 3 * time.Second

// A child can outlive the worker and keep the pipe open. Let the reader
// consume buffered records, but never let such a child pin it indefinitely.
func (w *workerProc) closeOutput(stdout *os.File) {
	defer stdout.Close()
	select {
	case <-w.conn.Done():
		return
	case <-w.exited:
	}
	select {
	case <-w.conn.Done():
	case <-time.After(workerExitGrace):
	}
}

// killWorker terminates a worker's process group after identity check.
func (ag *Agent) killWorker(w *workerProc) {
	_ = w.stdin.Close()
	select {
	case <-w.exited:
		return
	case <-time.After(workerExitGrace):
	}
	w.release()
	_, _ = procid.TerminateVerifiedGroup(w.ident.PGID, w.ident.StartTime, 2*time.Second, 5*time.Second)
	select {
	case <-w.exited:
	case <-time.After(5 * time.Second):
	}
}

// readWorker handles worker messages. Journal-type messages are answered
// inline (fast, fsync only) so executor OnStarted never waits behind HTTP;
// event/artifact/complete go to the per-worker uplink queue.
func (ag *Agent) readWorker(w *workerProc) {
	defer close(w.uplink)
	for m := range w.conn.Incoming() {
		switch v := m.(type) {
		case *workerproto.Intent:
			ag.replyJournal(w, v.ID, v.AttemptID, v.Epoch, Record{Kind: RecIntent, AttemptID: v.AttemptID, Epoch: v.Epoch, Intent: v.Kind, TaskKey: v.TaskKey, Ordinal: v.Ordinal, Result: v.Result})
		case *workerproto.ProcessStarted:
			ag.replyJournal(w, v.ID, v.AttemptID, v.Epoch, Record{Kind: RecProcessStarted, AttemptID: v.AttemptID, Epoch: v.Epoch, TaskKey: v.TaskKey, Ordinal: v.Ordinal, PID: v.PID, StartTime: v.StartTime, PGID: v.PGID, Containment: v.Containment})
		case *workerproto.ProcessEnded:
			ag.replyJournal(w, v.ID, v.AttemptID, v.Epoch, Record{Kind: RecProcessEnded, AttemptID: v.AttemptID, Epoch: v.Epoch, TaskKey: v.TaskKey, Ordinal: v.Ordinal, PID: v.PID, StartTime: v.StartTime, Cleanup: v.Cleanup, CleanupNotes: knownCleanupNotes(v.CleanupNotes)})
		case *workerproto.Log:
			switch v.Code {
			case nodeproto.ReasonSourceEntriesLimitExceeded, nodeproto.ReasonSourceBytesLimitExceeded:
				ag.log("warn", "worker_log", "worker_id", w.id, "worker_code", v.Code, "detail", v.Message)
			default:
				ag.log("info", "worker_log", "worker_id", w.id, "worker_code", v.Code)
			}
		case *workerproto.ReclaimCache:
			go ag.replyReclaim(w, v)
		case *workerproto.Idle:
			ag.mu.Lock()
			if w.att == nil && w.state == nodeproto.WorkerBusy {
				w.state = nodeproto.WorkerIdle
			}
			// A drained worker exits once its attempt is done (drain).
			drained := w.draining && w.att == nil && !w.claimInFlight && !ag.shutting
			ag.mu.Unlock()
			if drained {
				go ag.stopWorker(w)
			}
			// The controller leases again only after a heartbeat reports idle.
			ag.heartbeatSoon()
		case *workerproto.Event, *workerproto.Artifact, *workerproto.Complete:
			w.uplink <- m
		default:
			ag.log("warn", "worker_protocol_error", "worker_id", w.id)
			_ = w.stdin.Close()
		}
	}
	if err := w.conn.Err(); err != nil {
		ag.log("warn", "worker_protocol_error", "worker_id", w.id)
		_ = w.stdin.Close()
	}
}

// knownCleanupNotes keeps a worker's cleanup notes that are in the closed
// set, once each. An unknown code is dropped rather than refused: refusing
// the process end would leave its intent open, which is worse than a lost
// explanation.
func knownCleanupNotes(in []string) []string {
	var out []string
	for _, c := range in {
		if nodeproto.ValidCleanupNote(c) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// replyReclaim answers a worker's request to free cache area room for its
// current attempt by removing unused project build caches.
func (ag *Agent) replyReclaim(w *workerProc, v *workerproto.ReclaimCache) {
	att := ag.currentAttempt(w)
	if att == nil || att.lease.AttemptID != v.AttemptID || att.lease.LeaseEpoch != v.Epoch || v.Bytes <= 0 {
		_ = w.conn.ReplyError(v.ID, workerproto.ErrInvalid)
		return
	}
	_ = w.conn.ReplyOK(v.ID, workerproto.ReclaimResult{Freed: ag.reclaimGoBuildCaches(ag.ctx, v.Bytes)})
}

// replyJournal fsyncs a record for the worker's current attempt and replies.
func (ag *Agent) replyJournal(w *workerProc, msgID, attemptID string, epoch int64, rec Record) {
	att := ag.currentAttempt(w)
	if att == nil || att.lease.AttemptID != attemptID || att.lease.LeaseEpoch != epoch {
		_ = w.conn.ReplyError(msgID, workerproto.ErrInvalid)
		return
	}
	if err := ag.journal.Append(rec); err != nil {
		_ = w.conn.ReplyError(msgID, workerproto.ErrUnavailable)
		return
	}
	_ = w.conn.ReplyOK(msgID, nil)
}

func (ag *Agent) currentAttempt(w *workerProc) *activeAttempt {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	return w.att
}

func (ag *Agent) serveUplink(w *workerProc) {
	defer close(w.outputDone)
	for m := range w.uplink {
		switch v := m.(type) {
		case *workerproto.Event:
			ag.forwardEvent(w, v)
		case *workerproto.Artifact:
			ag.forwardArtifact(w, v)
		case *workerproto.Complete:
			ag.forwardComplete(w, v)
		}
	}
}

func replyCode(err error) string {
	var ae *APIError
	switch {
	case IsStale(err):
		return workerproto.ErrStaleAttempt
	case errors.As(err, &ae) && ae.Code == nodeproto.CodeIntegrityMismatch:
		return workerproto.ErrIntegrityMismatch
	case errors.As(err, &ae) && ae.Status == 409:
		return workerproto.ErrConflict
	case errors.As(err, &ae) && ae.Status >= 400 && ae.Status < 500:
		return workerproto.ErrInvalid
	}
	return workerproto.ErrUnavailable
}

func (ag *Agent) checkAttempt(w *workerProc, attemptID string, epoch int64) (*activeAttempt, string) {
	att := ag.currentAttempt(w)
	if att == nil || att.lease.AttemptID != attemptID || att.lease.LeaseEpoch != epoch {
		return nil, workerproto.ErrInvalid
	}
	if att.isStale() {
		return nil, workerproto.ErrStaleAttempt
	}
	return att, ""
}

func (ag *Agent) forwardEvent(w *workerProc, v *workerproto.Event) {
	att, code := ag.checkAttempt(w, v.AttemptID, v.Epoch)
	if att == nil {
		_ = w.conn.ReplyError(v.ID, code)
		return
	}
	var payload any = v.Payload
	req := nodeproto.EventRequest{WorkerID: w.id, LeaseEpoch: v.Epoch, ClientEventID: v.ClientEventID, Kind: v.Kind, Payload: payload}
	var raw json.RawMessage
	err := ag.untilAnswered(att, func() error {
		var e error
		raw, e = ag.client.Event(ag.ctx, v.AttemptID, req)
		return e
	})
	if err != nil {
		ag.noteStale(att, err)
		_ = w.conn.ReplyError(v.ID, replyCode(err))
		return
	}
	if v.Kind == nodeproto.EventSnapshotFixed && v.SnapshotRoot != "" {
		var p nodeproto.SnapshotFixedPayload
		if json.Unmarshal(v.Payload, &p) == nil && withinResolved(ag.dataRoot(), v.SnapshotRoot) {
			if err := ag.cache.put(p.ManifestDigest, v.SnapshotRoot); err != nil {
				ag.log("warn", "snapshot_cache_write_failed", "attempt_id", v.AttemptID)
			}
		}
	}
	_ = w.conn.Send(&workerproto.Reply{Header: workerproto.Header{ReplyTo: v.ID}, OK: true, Result: raw})
}

func (ag *Agent) noteStale(att *activeAttempt, err error) {
	if IsStale(err) {
		ag.leaseLost(att, "stale_attempt")
	}
}

// readArtifact opens path without following a final symlink, requires a
// regular file inside the worker scratch or the snapshot data root, and
// returns its bytes; the hash is computed from these same bytes.
func (ag *Agent) readArtifact(w *workerProc, path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("relative path")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	resolved := filepath.Join(parent, filepath.Base(path))
	ok := false
	for _, root := range []string{filepath.Join(w.dir, "scratch"), ag.dataRoot()} {
		if r, err := filepath.EvalSymlinks(root); err == nil && within(r, resolved) {
			ok = true
		}
	}
	if !ok {
		return nil, errors.New("artifact outside allowed roots")
	}
	f, err := openNoFollow(resolved)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if info.Size() > nodeproto.MaxArtifactBytes {
		return nil, errors.New("artifact too large")
	}
	b, err := io.ReadAll(io.LimitReader(f, nodeproto.MaxArtifactBytes+1))
	if err != nil || int64(len(b)) > nodeproto.MaxArtifactBytes {
		return nil, errors.New("artifact too large")
	}
	return b, nil
}

// withinResolved compares after resolving symlinks on both sides (snapshot acquisition
// returns resolved snapshot roots; the state dir may sit behind a symlink).
func withinResolved(root, p string) bool {
	r, err1 := filepath.EvalSymlinks(root)
	q, err2 := filepath.EvalSymlinks(p)
	return err1 == nil && err2 == nil && within(r, q)
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// uploadArtifact sends the bytes and repeats transient answers, each time
// with the whole body again: a retryable 503 can mean the controller's copy
// was removed before it was recorded (another project's deletion or a
// retention sweep removed the same content), so nothing on the controller is
// assumed to hold the bytes already.
func (ag *Agent) uploadArtifact(att *activeAttempt, clientID, workerID, role, media, sha string, body []byte) (nodeproto.ArtifactResponse, error) {
	var resp nodeproto.ArtifactResponse
	err := ag.untilAnswered(att, func() error {
		var e error
		resp, e = ag.client.PutArtifact(ag.ctx, att.lease.AttemptID, clientID, workerID, att.lease.LeaseEpoch, role, media, sha, body)
		return e
	})
	return resp, err
}

func (ag *Agent) forwardArtifact(w *workerProc, v *workerproto.Artifact) {
	att, code := ag.checkAttempt(w, v.AttemptID, v.Epoch)
	if att == nil {
		_ = w.conn.ReplyError(v.ID, code)
		return
	}
	if !nodeproto.ValidArtifactRole(v.Role) || v.MediaType == "" {
		_ = w.conn.ReplyError(v.ID, workerproto.ErrInvalid)
		return
	}
	data, err := ag.readArtifact(w, v.Path)
	if err != nil {
		ag.log("warn", "artifact_refused", "attempt_id", v.AttemptID)
		_ = w.conn.ReplyError(v.ID, workerproto.ErrInvalid)
		return
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if sha != v.SHA256 || int64(len(data)) != v.SizeBytes {
		_ = w.conn.ReplyError(v.ID, workerproto.ErrIntegrityMismatch)
		return
	}
	resp, err := ag.uploadArtifact(att, v.ClientArtifactID, w.id, v.Role, v.MediaType, sha, data)
	if err != nil {
		ag.noteStale(att, err)
		_ = w.conn.ReplyError(v.ID, replyCode(err))
		return
	}
	att.mu.Lock()
	att.artifactIDs[v.ClientArtifactID] = resp.ArtifactID
	att.mu.Unlock()
	_ = w.conn.ReplyOK(v.ID, map[string]string{"artifact_id": resp.ArtifactID})
}

// forwardComplete posts complete and records the real cleanup result. If the
// controller rejects it (lease lost) the cleanup is reported separately.
func (ag *Agent) forwardComplete(w *workerProc, v *workerproto.Complete) {
	ag.mu.Lock()
	att := w.att
	if att == nil || att.lease.AttemptID != v.AttemptID || att.lease.LeaseEpoch != v.Epoch || w.completing != nil {
		ag.mu.Unlock()
		_ = w.conn.ReplyError(v.ID, workerproto.ErrInvalid)
		return
	}
	// Claim this completion under the same lock as exit reconciliation.
	w.completing = make(chan struct{})
	ag.mu.Unlock()
	att.stopWatch()
	cleanup := v.CleanupState
	if cleanup != nodeproto.CleanupConfirmed {
		cleanup = nodeproto.CleanupUncertain
	}
	// The journal is the second opinion: an open intent or an uncertain
	// process end overrides a worker claim of confirmed. It also says why,
	// which the controller keeps for the recovery screen.
	journalUncertain, notes := ag.journalCleanup(v.AttemptID)
	if journalUncertain {
		cleanup = nodeproto.CleanupUncertain
	}
	req := nodeproto.CompleteRequest{WorkerID: w.id, LeaseEpoch: v.Epoch, Outcome: v.Outcome, CleanupState: cleanup, Reason: v.Reason}
	if cleanup == nodeproto.CleanupUncertain {
		req.CleanupNotes = notes
	}
	if v.ResultManifestClientArtifact != nil {
		att.mu.Lock()
		id := att.artifactIDs[*v.ResultManifestClientArtifact]
		att.mu.Unlock()
		if id != "" {
			req.ResultManifestID = &id
		}
	}
	// Always try: the local lease-margin watchdog may fire while the server
	// lease is still valid; the controller decides staleness (409).
	err := ag.untilAnswered(att, func() error {
		_, e := ag.client.Complete(ag.ctx, v.AttemptID, req)
		return e
	})
	outcome := v.Outcome
	if err != nil {
		outcome = "rejected"
		ag.log("warn", "complete_rejected", "attempt_id", v.AttemptID, "reply_code", replyCode(err))
		// Report the real cleanup through the heartbeat (stale lease path).
		method := v.CleanupMethod
		if method == "" {
			method = nodeproto.MethodProcessGroupEmpty
		}
		_ = ag.journal.Append(Record{Kind: RecCleanupPending, AttemptID: v.AttemptID, WorkerID: w.id, Epoch: v.Epoch, CleanupState: cleanup, Method: method, VerifiedAt: time.Now().UTC()})
	}
	_ = ag.journal.Append(Record{Kind: RecAttemptDone, AttemptID: v.AttemptID, Outcome: outcome, CleanupState: cleanup})
	ag.mu.Lock()
	w.att = nil // state stays busy until the worker's own idle message
	close(w.completing)
	w.completing = nil
	ag.mu.Unlock()
	ag.log("info", "attempt_completed", "attempt_id", v.AttemptID, "outcome", outcome, "cleanup_state", cleanup)
	if err != nil {
		_ = w.conn.ReplyError(v.ID, replyCode(err))
	} else {
		_ = w.conn.ReplyOK(v.ID, nil)
	}
	// The controller leases again only after a heartbeat reports it idle.
	ag.heartbeatSoon()
}

// journalCleanup reads why the journal holds the attempt's cleanup
// uncertain: an open or uncertain source acquisition, a torn journal, a
// started process without a recorded end, or a process that ended
// uncertain (with the executor's notes, or note_not_recorded when its
// record has none). uncertain is false when the journal shows none of them.
func (ag *Agent) journalCleanup(attemptID string) (uncertain bool, notes []nodeproto.CleanupNote) {
	ag.journal.With(func(j *Journal) {
		a := j.Attempts[attemptID]
		if a == nil {
			return
		}
		add := func(task, code string) {
			uncertain = true
			notes = append(notes, nodeproto.CleanupNote{TaskKey: task, Code: code})
		}
		if a.SourceOpen {
			add("", nodeproto.CleanupNoteSourceAcquireUnfinished)
		}
		if a.SourceUncertain {
			add("", nodeproto.CleanupNoteSourceAcquireUncertain)
		}
		if j.Torn {
			add("", nodeproto.CleanupNoteJournalTorn)
		}
		for _, p := range a.Procs {
			switch {
			case !p.Ended:
				add(p.TaskKey, nodeproto.CleanupNoteProcessEndNotRecorded)
			case p.Cleanup == "uncertain":
				known := false
				for _, code := range p.CleanupNotes {
					if nodeproto.ValidCleanupNote(code) {
						add(p.TaskKey, code)
						known = true
					}
				}
				if !known {
					add(p.TaskKey, nodeproto.CleanupNoteNotRecorded)
				}
			}
		}
		// Uncertain without any reason above cannot happen today; it still
		// counts, with no note (the controller shows the reason as unknown).
		uncertain = uncertain || a.Uncertain
	})
	return uncertain, nodeproto.NormalizeCleanupNotes(notes)
}
