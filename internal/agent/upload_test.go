package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// TC-509 (node part): when the controller answers an upload with a
// retryable 503 (its copy of the bytes was removed before it was recorded),
// the node sends the whole body again and the second answer is used.
func TestUploadSendsTheBytesAgainAfterARetryableAnswer(t *testing.T) {
	body := []byte("shared tool output")
	sum := sha256.Sum256(body)
	sha := hex.EncodeToString(sum[:])
	var mu sync.Mutex
	var got [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, b)
		n := len(got)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAVAILABLE","message":"upload the artifact again","retryable":true,"request_id":"r","details":{}}}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(nodeproto.ArtifactResponse{ArtifactID: "a1", SHA256: r.Header.Get(nodeproto.HeaderContentSHA256), SizeBytes: int64(len(b)), Finalized: true})
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ag := &Agent{ctx: t.Context(), client: c}
	resp, err := ag.uploadArtifact(&activeAttempt{lease: nodeproto.Lease{AttemptID: "att", LeaseEpoch: 1}}, "client", "worker", "stdout", "text/plain", sha, body)
	if err != nil || resp.ArtifactID != "a1" {
		t.Fatalf("upload %+v %v", resp, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || string(got[0]) != string(body) || string(got[1]) != string(body) {
		t.Fatalf("requests %q", got)
	}
}
