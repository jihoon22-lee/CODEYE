package space

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// How long a call waits. The model's tool call has to answer within
// OpenCode's own limit, whatever the command does.
const (
	runWait       = 120 * time.Second
	maxOutputWait = 110 * time.Second
	startWait     = 90 * time.Second
	// openWait bounds the making of a space.
	openWait = 30 * time.Second
	// settleWait is how long an ended command's output may still arrive.
	settleWait = time.Second
	// stopGrace is the time between asking a command to end and ending it.
	stopGrace = 5 * time.Second
	// maxRunning bounds the commands of one space that run at a time.
	maxRunning = 64
	// maxCommandBytes bounds one command line: longer text is a file.
	maxCommandBytes = 64 << 10
)

// Space is one stage's open space.
type Space struct {
	attempt *Attempt
	stage   Stage
	dir     string
	offers  Offers
	env     []string
	w       *wire
	gate    *gateway
	find    *browserFinder

	cancel context.CancelFunc
	ended  chan struct{} // the executor's run returned; result is set
	result executor.Result
	gone   chan struct{} // the init answers no more
	once   sync.Once

	mu      sync.Mutex
	n       int64
	waiting map[int64]chan reply
	running map[string]*process // every command of this space, ended ones too
	closing bool
	// The browser, once a step started it. pages lets one step at a time
	// use it.
	browsers int
	page     *browser
	pages    sync.Mutex
	// kept is the running database whose data the next space gets.
	kept      *process
	databases sync.Mutex
	// answerWait is how long a started browser has for one answer.
	answerWait time.Duration
}

type reply struct {
	answer
	files []*os.File
}

// process is one command of an open space.
type process struct {
	record *Command
	out    *capture
	exited chan struct{} // the first process ended; the record says how
	kept   chan struct{} // the output file is final

	stopping bool // guarded by Space.mu
	left     int  // processes that outlived the first one, at its end
}

// Probe opens an empty space, runs one command in it and closes it again.
func Probe(ctx context.Context, self string) Availability {
	dir, err := os.MkdirTemp("", "codeye-space-")
	if err != nil {
		return Availability{Reason: ReasonInitFailed, Detail: "no temporary directory"}
	}
	defer source.Remove(dir)
	fail := func(err error) Availability {
		var r *Refusal
		if errors.As(err, &r) {
			return Availability{Reason: r.Code, Detail: r.Detail}
		}
		return Availability{Reason: ReasonInitFailed, Detail: err.Error()}
	}
	work := filepath.Join(dir, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		return fail(err)
	}
	a, err := NewAttempt(Config{Self: self, Workspace: work, Dir: filepath.Join(dir, "attempt"), TempParent: dir})
	if err != nil {
		return fail(err)
	}
	s, err := a.Open(ctx, &executor.Executor{}, Stage{ID: "probe", Timeout: time.Minute})
	if err != nil {
		return fail(err)
	}
	r, err := s.Run(ctx, "test -w . && test ! -w /usr", "probe")
	if res := s.Close(); res.RecoveryRequired() {
		return Availability{Reason: ReasonInitFailed, Detail: "the end of the space was not confirmed"}
	}
	if err != nil {
		return fail(err)
	}
	if r.Command.ExitCode == nil || *r.Command.ExitCode != 0 {
		return Availability{Reason: ReasonInitFailed, Detail: "a command did not run in the space"}
	}
	return Availability{Available: true}
}

// Open starts a stage's space through runner: one executor run whose end is
// the end of everything in it. The run ends with ctx, with the stage's
// timeout or with Close. A node that cannot open one gets a Refusal with a
// Reason code.
func (a *Attempt) Open(ctx context.Context, runner executor.Runner, stage Stage) (_ *Space, err error) {
	a.mu.Lock()
	a.spaces++
	dir := filepath.Join(a.spacesDir(), strconv.Itoa(a.spaces))
	a.mu.Unlock()
	for _, d := range []string{dir, filepath.Join(dir, "root"), filepath.Join(dir, "tmp")} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return nil, err
		}
	}
	s := &Space{attempt: a, stage: stage, dir: dir, answerWait: cdpWait, ended: make(chan struct{}), gone: make(chan struct{}), cancel: func() {},
		waiting: map[int64]chan reply{}, running: map[string]*process{}}
	started := false
	defer func() {
		if err != nil {
			if started {
				s.cancel()
				<-s.ended
			}
			if s.w != nil {
				s.w.close()
			}
			_ = source.Remove(dir)
		}
	}()
	if stage.Packages {
		s.gate = newGateway(a.cfg.Registries)
	}
	s.find = newBrowserFinder(a.cfg.Browser, os.Getenv("PATH"), a.accountHome(), a.sight())
	if stage.KeepDatabase {
		err = os.MkdirAll(a.databaseDir(), 0o700)
	} else {
		err = source.Remove(a.databaseDir())
	}
	if err != nil {
		return nil, err
	}
	plan, err := a.plan(dir, s.find, s.gate != nil, stage.KeepDatabase)
	if err != nil {
		return nil, err
	}
	for _, k := range slices.Sorted(maps.Keys(plan.env)) {
		s.env = append(s.env, k+"="+plan.env[k])
	}
	s.offers = Offers{Browser: s.find.any(), Database: a.postgresDir() != "", Packages: s.gate != nil, Public: s.gate != nil && !a.cfg.Registries.Offline}

	d, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	l, err := net.ListenUnix("unixpacket", socketAddress(d, controlSocket))
	if err != nil {
		return nil, err
	}
	defer l.Close()
	_ = l.SetDeadline(time.Now().Add(openWait))

	runCtx, cancel := context.WithCancel(ctx)
	s.cancel, started = cancel, true
	timeout := stage.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	go func() {
		defer close(s.ended)
		s.result = runner.Run(runCtx, executor.Spec{TaskID: stage.TaskID, AttemptEpoch: stage.AttemptEpoch,
			Executable: a.cfg.Self, Args: []string{InitCommand, "launch", dir}, WorkspaceRoot: a.cfg.Workspace, Dir: a.cfg.Workspace,
			ProtectedRoots: a.cfg.ProtectedRoots, TempParent: a.cfg.TempParent, Env: map[string]string{}, Timeout: timeout, Grace: stopGrace})
		_ = l.Close()
	}()
	conn, err := l.AcceptUnix()
	if err != nil {
		cancel()
		<-s.ended
		return nil, &Refusal{ReasonInitFailed, "the init did not start: " + runProblem(s.result)}
	}
	s.w = &wire{conn: conn}
	plan.setup.CommandPath = plan.env["PATH"]
	if err := s.w.send(plan.setup); err != nil {
		return nil, &Refusal{ReasonInitFailed, err.Error()}
	}
	_ = conn.SetReadDeadline(time.Now().Add(openWait))
	var first answer
	files, err := s.w.receive(&first)
	if err != nil {
		return nil, &Refusal{ReasonInitFailed, "the init did not answer"}
	}
	if first.Event != eventReady {
		closeFiles(files)
		return nil, &Refusal{first.Reason, first.Error}
	}
	if first.Programs.Valid() {
		s.offers.Programs = first.Programs
	}
	_ = conn.SetReadDeadline(time.Time{})
	if s.gate != nil {
		if len(files) != 1 {
			closeFiles(files)
			return nil, &Refusal{ReasonInitFailed, "no gateway port"}
		}
		inner, err := net.FileListener(files[0])
		closeFiles(files)
		if err != nil {
			return nil, &Refusal{ReasonInitFailed, err.Error()}
		}
		s.gate.serve(inner)
	}
	go s.listen()
	return s, nil
}

// runProblem says why an executor run ended before the space was up.
func runProblem(r executor.Result) string {
	parts := []string{string(r.Status)}
	for _, p := range []string{r.Reason, r.Detail, strings.TrimSpace(string(r.Stderr.Data))} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// listen takes the init's answers until it is gone.
func (s *Space) listen() {
	defer func() {
		s.mu.Lock()
		close(s.gone)
		for n, c := range s.waiting {
			delete(s.waiting, n)
			close(c)
		}
		s.mu.Unlock()
	}()
	for {
		var a answer
		files, err := s.w.receive(&a)
		if err != nil {
			return
		}
		if a.Event == eventExited {
			closeFiles(files)
			s.mu.Lock()
			p := s.running[a.ID]
			s.mu.Unlock()
			if p != nil {
				s.finished(p, a)
			}
			continue
		}
		s.mu.Lock()
		c := s.waiting[a.N]
		delete(s.waiting, a.N)
		s.mu.Unlock()
		if c == nil {
			closeFiles(files)
			continue
		}
		c <- reply{a, files}
	}
}

var errEnded = &Refusal{RefuseEnded, "the space of this stage has ended; its commands and apps are gone"}

// ask sends one request and waits for its answer. An answer's Error is the
// init's refusal and comes back as an error.
func (s *Space) ask(ctx context.Context, r request, files ...*os.File) (reply, error) {
	c := make(chan reply, 1)
	s.mu.Lock()
	select {
	case <-s.gone:
		s.mu.Unlock()
		return reply{}, errEnded
	default:
	}
	s.n++
	r.N = s.n
	s.waiting[r.N] = c
	s.mu.Unlock()
	if err := s.w.send(r, files...); err != nil {
		s.mu.Lock()
		delete(s.waiting, r.N)
		s.mu.Unlock()
		if errors.Is(err, syscall.EPIPE) || errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.ECONNRESET) {
			return reply{}, errEnded
		}
		return reply{}, err
	}
	select {
	case got, ok := <-c:
		if !ok {
			return reply{}, errEnded
		}
		if got.Error != "" {
			closeFiles(got.files)
			return reply{}, errors.New(got.Error)
		}
		return got, nil
	case <-ctx.Done():
		// The answer may still come: its files must not stay open.
		go func() {
			if got, ok := <-c; ok {
				closeFiles(got.files)
			}
		}()
		return reply{}, ctx.Err()
	}
}

// Offers is what this space can do.
func (s *Space) Offers() Offers { return s.offers }

// program is a command as start takes it.
type program struct {
	kind    Kind
	purpose string
	shown   string // the command as the record shows it
	argv    []string
	env     []string
	stdin   []byte
	extra   []*os.File // descriptors from 3 on; start closes them
}

// start numbers a command and runs it in the working copy.
func (s *Space) start(ctx context.Context, g program) (*process, error) {
	defer func() { closeFiles(g.extra) }()
	s.mu.Lock()
	alive := 0
	for _, p := range s.running {
		select {
		case <-p.exited:
		default:
			alive++
		}
	}
	closing := s.closing
	s.mu.Unlock()
	switch {
	case closing:
		return nil, errEnded
	case alive >= maxRunning:
		return nil, &Refusal{RefuseTooMany, fmt.Sprintf("%d commands are running; stop one first", alive)}
	}
	a := s.attempt
	rec := a.record(s.stage.ID, g.kind, g.purpose, g.shown)
	out, err := newCapture(filepath.Join(a.OutputDir(), rec.ID+".log"), a.redact, a.fileLimit)
	p := &process{record: rec, out: out, exited: make(chan struct{}), kept: make(chan struct{})}
	fail := func(err error) (*process, error) {
		now := time.Now().UTC()
		a.update(rec, func(c *Command) { c.State, c.EndedAt = StateNotStarted, &now })
		if out != nil {
			close(out.eof)
			s.keep(p)
		}
		var r *Refusal
		if errors.As(err, &r) {
			return nil, err
		}
		return nil, &Refusal{RefuseNotStarted, rec.ID + ": " + err.Error()}
	}
	if err != nil {
		return fail(err)
	}
	stdin, err := inputFile(s.dir, g.stdin)
	if err != nil {
		return fail(err)
	}
	defer stdin.Close()
	r, w, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	defer w.Close()
	s.mu.Lock()
	s.running[rec.ID] = p
	s.mu.Unlock()
	// The call may be given up while the command starts; the command is
	// then running and must be known as such.
	req := request{Op: opSpawn, ID: rec.ID, Argv: g.argv, Env: append(slices.Clone(s.env), g.env...), Dir: WorkDir}
	if _, err := s.ask(context.WithoutCancel(ctx), req, append([]*os.File{stdin, w, w}, g.extra...)...); err != nil {
		s.mu.Lock()
		delete(s.running, rec.ID)
		s.mu.Unlock()
		_ = r.Close()
		return fail(err)
	}
	a.update(rec, func(c *Command) { c.Output = rec.ID + ".log" })
	go func() {
		defer r.Close()
		out.follow(r)
		s.keep(p)
	}()
	return p, nil
}

// inputFile is a command's standard input: b, or nothing.
func inputFile(dir string, b []byte) (*os.File, error) {
	if len(b) == 0 {
		return os.Open(os.DevNull)
	}
	f, err := os.CreateTemp(dir, "input-")
	if err != nil {
		return nil, err
	}
	_ = os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return nil, err
	}
	if _, err := f.Seek(0, 0); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// keep makes p's output file final and notes it in the record.
func (s *Space) keep(p *process) {
	select {
	case <-p.kept:
		return
	default:
	}
	digest, err := p.out.finish()
	total, dropped := p.out.size()
	s.attempt.update(p.record, func(c *Command) {
		c.OutputBytes, c.OutputDropped, c.OutputSHA256 = total, dropped, digest
		if err != nil {
			c.Output = ""
		}
	})
	close(p.kept)
}

// finished notes how the first process of p ended.
func (s *Space) finished(p *process, a answer) {
	now := time.Now().UTC()
	s.mu.Lock()
	state := StateExited
	switch {
	case p.stopping:
		state = StateStopped
	case s.closing:
		state = StateSpaceEnded
	}
	p.left = a.Left
	s.mu.Unlock()
	s.attempt.update(p.record, func(c *Command) { c.State, c.EndedAt, c.ExitCode, c.Signal = state, &now, a.Exit, a.Signal })
	close(p.exited)
}

// Run starts one shell command and waits for it. One that needs longer goes
// on, and Output reads on by its number.
func (s *Space) Run(ctx context.Context, command, purpose string) (Reply, error) {
	argv, err := shell(command)
	if err != nil {
		return Reply{}, err
	}
	p, err := s.start(ctx, program{kind: KindShell, purpose: purpose, shown: command, argv: argv})
	if err != nil {
		return Reply{}, err
	}
	s.wait(ctx, p, runWait)
	return s.reply(p, true), nil
}

// shell is the argv of a command line: the line is one argument and nothing
// of the platform's is joined to it.
func shell(command string) ([]string, error) {
	switch {
	case strings.TrimSpace(command) == "":
		return nil, &Refusal{RefuseCommand, "the command is empty"}
	case strings.ContainsRune(command, 0):
		return nil, &Refusal{RefuseCommand, "the command holds a NUL"}
	case len(command) > maxCommandBytes:
		return nil, &Refusal{RefuseCommand, fmt.Sprintf("the command is longer than %d bytes; write a file and run it", maxCommandBytes)}
	}
	sh := "/bin/bash"
	if _, err := os.Stat(sh); err != nil {
		sh = "/bin/sh"
	}
	return []string{sh, "-c", command}, nil
}

// wait returns when p ended and its output arrived, or after d.
func (s *Space) wait(ctx context.Context, p *process, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-p.exited:
	case <-s.gone:
		return
	case <-t.C:
		return
	case <-ctx.Done():
		return
	}
	// What the command left behind may hold the output open for good. Once
	// it is closed, only the masking of the kept file is awaited.
	settle := time.NewTimer(settleWait)
	defer settle.Stop()
	select {
	case <-p.out.eof:
		select {
		case <-p.kept:
		case <-ctx.Done():
		}
	case <-settle.C:
	case <-ctx.Done():
	}
}

// reply is p's record and output now: the whole output, or what is new
// since the last read. An ended command with nothing new shows it all again.
func (s *Space) reply(p *process, whole bool) Reply {
	rec := s.attempt.update(p.record, nil)
	running := rec.State == StateRunning
	r := Reply{Command: rec}
	if whole {
		r.Output = p.out.all(running)
	} else if r.Output = p.out.next(running); r.Output == "" && !running {
		r.Output = p.out.all(false)
	}
	select {
	case <-p.kept:
	default:
		if s.mu.Lock(); !running && p.left > 0 {
			r.Left = p.left
		}
		s.mu.Unlock()
	}
	return r
}

// process is the command id of this space.
func (s *Space) process(id string) (*process, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	s.mu.Lock()
	p := s.running[id]
	s.mu.Unlock()
	if p != nil {
		return p, nil
	}
	for _, c := range s.attempt.Commands() {
		if c.ID == id {
			return nil, &Refusal{RefuseNoCommand, id + " ran in the stage " + c.Stage + " and is over; its output is " + insideOutput + "/" + id + ".log"}
		}
	}
	return nil, &Refusal{RefuseNoCommand, "there is no command " + strconv.QuoteToASCII(id)}
}

// Output reads on in a command's output and waits up to wait for its end.
func (s *Space) Output(ctx context.Context, id string, wait time.Duration) (Reply, error) {
	p, err := s.process(id)
	if err != nil {
		return Reply{}, err
	}
	s.wait(ctx, p, min(max(wait, 0), maxOutputWait))
	return s.reply(p, false), nil
}

// Stop ends a command and every process it started, also those that
// outlived it.
func (s *Space) Stop(ctx context.Context, id string) (Reply, error) {
	p, err := s.process(id)
	if err != nil {
		return Reply{}, err
	}
	if err := s.stop(ctx, p); err != nil {
		return Reply{}, err
	}
	return s.reply(p, false), nil
}

func (s *Space) stop(ctx context.Context, p *process) error {
	s.mu.Lock()
	p.stopping = true
	s.mu.Unlock()
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		deadline := time.Now().Add(stopGrace)
		for send := int(sig); ; {
			got, err := s.ask(ctx, request{Op: opSignal, ID: p.record.ID, Signal: send})
			if err != nil {
				return err
			}
			if got.Left == 0 {
				s.mu.Lock()
				p.left = 0
				s.mu.Unlock()
				s.wait(ctx, p, settleWait)
				return nil
			}
			if time.Now().After(deadline) {
				break
			}
			if sig == syscall.SIGTERM {
				send = 0 // once is a request; the rest only looks
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	return &Refusal{RefuseNotStarted, p.record.ID + " did not end"}
}

// dial connects to an address of the space's loopback.
func (s *Space) dial(ctx context.Context, addr string) (net.Conn, error) {
	got, err := s.ask(ctx, request{Op: opDial, Address: addr})
	if err != nil {
		return nil, err
	}
	defer closeFiles(got.files)
	if len(got.files) != 1 {
		return nil, errors.New("no connection came back")
	}
	return net.FileConn(got.files[0])
}

// Close ends the space and every process in it, and makes the records
// final. The result says whether the end was confirmed. Close may be called
// again.
func (s *Space) Close() executor.Result {
	s.once.Do(func() {
		s.mu.Lock()
		s.closing = true
		s.mu.Unlock()
		_ = s.w.send(request{Op: opClose})
		select {
		case <-s.ended:
		case <-time.After(closeGrace + 5*time.Second):
		}
		s.cancel()
		<-s.ended
		s.w.close()
		<-s.gone
		s.pages.Lock()
		if s.page != nil {
			_ = s.page.conn.out.Close()
		}
		s.pages.Unlock()
		if s.gate != nil {
			s.gate.close()
			s.attempt.addConnections(s.gate.connections())
		}
		s.mu.Lock()
		all := slices.Collect(maps.Values(s.running))
		s.mu.Unlock()
		now := time.Now().UTC()
		for _, p := range all {
			select {
			case <-p.exited:
			default:
				s.attempt.update(p.record, func(c *Command) { c.State, c.EndedAt = StateSpaceEnded, &now })
			}
			// Every writer is gone, so the output ends by itself.
			select {
			case <-p.kept:
			case <-time.After(5 * time.Second):
			}
		}
		_ = source.Remove(s.dir)
	})
	return s.result
}
