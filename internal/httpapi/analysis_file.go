package httpapi

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"

	"github.com/jihoon22-lee/CODEYE/internal/artifactstore"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// analysisFileTypes are the media types an analysis stage saves files with
// and the type each is sent as. A command writes whatever it likes, so its
// output is always sent as text, never as the page or script it may look like.
var analysisFileTypes = map[string]string{
	stagedoc.MediaOutput: "text/plain; charset=utf-8",
	stagedoc.MediaScreen: "image/png",
}

// GET /runs/{id}/analysis-files/{artifact_id}
//
// One file an analysis stage saved: a command's output or a screen the report
// names by artifact_id. The report's readers may read it. The bytes are
// matched to their recorded digest before the first one is sent.
func (s *Server) getAnalysisFile(q *request) {
	if q.r.URL.RawQuery != "" {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "unknown query parameter", false)
		return
	}
	if s.artifacts == nil {
		writeError(q.w, q.r, http.StatusServiceUnavailable, "UNAVAILABLE", "service temporarily unavailable", true)
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	a, removed, err := s.store.StageFile(ctx, q.session.UserID, q.params[0], q.params[1])
	if err != nil {
		s.storeError(q, err)
		return
	}
	contentType, ok := analysisFileTypes[a.MediaType]
	if !ok {
		writeError(q.w, q.r, http.StatusNotFound, "NOT_FOUND", "not found", false)
		return
	}
	if removed {
		writeError(q.w, q.r, http.StatusGone, "RAW_EVIDENCE_REMOVED", "the retention sweep removed this file", false)
		return
	}
	body, err := s.readArtifact(a)
	if err != nil {
		s.log.Error("saved analysis file could not be read", "artifact_id", a.ID, "error_class", errorClass(err))
		if errors.Is(err, artifactstore.ErrIntegrity) || errors.Is(err, fs.ErrNotExist) {
			writeError(q.w, q.r, http.StatusInternalServerError, "INTERNAL", "the saved file is missing or changed", false)
			return
		}
		writeError(q.w, q.r, http.StatusServiceUnavailable, "UNAVAILABLE", "service temporarily unavailable", true)
		return
	}
	h := q.w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Type", contentType)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	h.Set("ETag", `"`+a.SHA256+`"`)
	q.w.WriteHeader(http.StatusOK)
	_, _ = q.w.Write(body)
}

// readArtifact is the whole content of a, or ErrIntegrity when it is not what
// was recorded.
func (s *Server) readArtifact(a postgres.ArtifactRecord) ([]byte, error) {
	f, err := s.artifacts.Open(a.StorageKey)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, a.SizeBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) != a.SizeBytes || domain.Digest(b) != a.SHA256 {
		return nil, artifactstore.ErrIntegrity
	}
	return b, nil
}
