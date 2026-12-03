package postgres

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/artifactstore"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// A content-addressed file shared between projects against a concurrent
// upload of the same bytes, with the real artifact store and the real
// remover (docs/OPERATIONS.md#보존-정리, decision A98, TC-509). Skips (NOT
// executed) without CODEYE_TEST_DATABASE_URL.

// filesFixture is an attempt holding a lease, an artifact store, and a
// content X no present row references, queued for removal (as another
// project's deletion or a retention sweep leaves it).
type filesFixture struct {
	e     *nodeEnv
	n     testNode
	o     Ownership
	store *artifactstore.Store
	body  []byte
	sha   string
}

func newFilesFixture(t *testing.T) *filesFixture {
	e := newNodeEnv(t)
	n := e.enroll("a", e.root.ID)
	e.idle(n)
	e.enqueue("r1", deepReview)
	o := owner(n, e.claimOK(n, n.workers[0], "k1"))
	store, err := artifactstore.Open(filepath.Join(t.TempDir(), "artifacts"))
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("tool output that two projects share")
	return &filesFixture{e: e, n: n, o: o, store: store, body: body, sha: domain.Digest(body)}
}

func (f *filesFixture) put() {
	f.e.t.Helper()
	if _, err := f.store.Put(bytes.NewReader(f.body), f.sha, int64(len(f.body))); err != nil {
		f.e.t.Fatal(err)
	}
}

func (f *filesFixture) queue() {
	sqlExec(f.e.t, f.e.s, "INSERT INTO retention_files(sha256,size_bytes) VALUES($1,$2) ON CONFLICT DO NOTHING", f.sha, len(f.body))
}

func (f *filesFixture) upload(client string, present func() bool) error {
	_, err := f.e.s.FinalizeArtifact(f.e.ctx, f.n.id, f.o, ArtifactUpload{ClientArtifactID: client, Role: "stdout", MediaType: "text/plain",
		SHA256: f.sha, StorageKey: artifactstore.Key(f.sha), SizeBytes: int64(len(f.body)), Present: present})
	return err
}

func (f *filesFixture) present() bool { return f.store.Present(f.sha, int64(len(f.body))) }

func (f *filesFixture) reclaim() ReclaimResult {
	f.e.t.Helper()
	r, err := f.e.s.ReclaimRetentionFiles(f.e.ctx, f.store.Remove, 10)
	if err != nil {
		f.e.t.Fatal(err)
	}
	return r
}

// invariant: every present row of X has its file.
func (f *filesFixture) invariant(step string) {
	f.e.t.Helper()
	rows := f.e.count("SELECT count(*) FROM artifacts WHERE sha256='" + f.sha + "' AND content_removed_at IS NULL")
	if rows > 0 && !f.present() {
		f.e.t.Fatalf("%s: %d rows of the content and no file", step, rows)
	}
}

// TC-509: put, then a remover, then finalize: the remover deletes the
// unreferenced file, the finalize sees it gone, records nothing and asks for
// the bytes again; uploaded again, it is recorded with its file.
func TestRemovalBetweenPutAndFinalize(t *testing.T) {
	f := newFilesFixture(t)
	f.queue()
	f.put()
	if r := f.reclaim(); r.Removed != 1 || f.present() {
		t.Fatalf("remover %+v, file present %v", r, f.present())
	}
	client := domain.NewID()
	if err := f.upload(client, f.present); !errors.Is(err, ErrArtifactContentGone) || !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("finalize of a removed file: %v", err)
	}
	if n := f.e.count("SELECT count(*) FROM artifacts WHERE sha256='" + f.sha + "'"); n != 0 {
		t.Fatalf("%d rows recorded for a file that is gone", n)
	}
	f.invariant("after the refused finalize")
	f.put()
	if err := f.upload(client, f.present); err != nil {
		t.Fatal(err)
	}
	f.invariant("after the second upload")
}

// TC-509: put, finalize, then a remover: the row is there first, so the
// remover keeps the file.
func TestRemovalAfterFinalizeKeepsTheFile(t *testing.T) {
	f := newFilesFixture(t)
	f.put()
	if err := f.upload(domain.NewID(), f.present); err != nil {
		t.Fatal(err)
	}
	f.queue()
	if r := f.reclaim(); r.Kept != 1 || r.Removed != 0 {
		t.Fatalf("remover %+v", r)
	}
	f.invariant("after the remover")
}

// TC-509: a remover that runs while a finalize is between its file check
// and its row cannot take the exclusive side (the finalize holds the shared
// side), leaves the file and reports itself blocked by something other than
// a backup (artifact_files_busy); the row is recorded and
// the next remover keeps the file. And a finalize that starts while a
// remover holds the exclusive side waits for it, then sees the file gone.
func TestRemoverAndFinalizeSerialize(t *testing.T) {
	f := newFilesFixture(t)
	f.queue()
	f.put()
	var during ReclaimResult
	err := f.upload(domain.NewID(), func() bool {
		ok := f.present()
		during = f.reclaim() // another connection, the shared side is held
		return ok
	})
	if err != nil {
		t.Fatal(err)
	}
	if !during.Blocked || during.BlockedBy != FilesBusyOther || during.Removed != 0 {
		t.Fatalf("remover during a finalize: %+v", during)
	}
	f.invariant("finalize with a remover in its window")
	if r := f.reclaim(); r.Kept != 1 {
		t.Fatalf("remover after the finalize %+v", r)
	}
	f.invariant("remover after the finalize")

	// The other order: the remover holds the exclusive side when the
	// finalize starts (from inside its remove call, on its own goroutine).
	g := newFilesFixture(t)
	g.queue()
	g.put()
	done := make(chan error, 1)
	r, err := g.e.s.ReclaimRetentionFiles(g.e.ctx, func(sha string) error {
		go func() { done <- g.upload(domain.NewID(), g.present) }()
		return g.store.Remove(sha)
	}, 10)
	if err != nil || r.Removed != 1 {
		t.Fatalf("remover %+v %v", r, err)
	}
	if err := <-done; !errors.Is(err, ErrArtifactContentGone) {
		t.Fatalf("finalize that waited for the remover: %v", err)
	}
	g.invariant("finalize after the remover")
}

// TC-509: codeye cleanup removes through the same lock: a referenced content
// stays, an unreferenced one goes.
func TestRemoveUnreferencedContent(t *testing.T) {
	f := newFilesFixture(t)
	f.put()
	removed, err := f.e.s.RemoveUnreferencedContent(f.e.ctx, f.sha, int64(len(f.body)), f.store.Remove)
	if err != nil || !removed || f.present() {
		t.Fatalf("unreferenced %v %v present %v", removed, err, f.present())
	}
	f.put()
	if err := f.upload(domain.NewID(), f.present); err != nil {
		t.Fatal(err)
	}
	removed, err = f.e.s.RemoveUnreferencedContent(f.e.ctx, f.sha, int64(len(f.body)), f.store.Remove)
	if err != nil || removed || !f.present() {
		t.Fatalf("referenced %v %v present %v", removed, err, f.present())
	}
}
