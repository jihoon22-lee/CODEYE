package stages

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// testSnapshot fixes files as a local project's snapshot.
func testSnapshot(t *testing.T, files map[string]string) source.Snapshot {
	t.Helper()
	return packtest.NewFixture(t, t.TempDir(), files, domain.Scope{Kind: "full"}).Job.Snapshot
}

func (w *toolWork) world() guide.World { return guide.World{} }
