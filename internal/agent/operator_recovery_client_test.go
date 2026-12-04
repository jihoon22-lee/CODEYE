package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// TC-697: the real client decoder (not a fake) ignores response fields it does
// not know, so an older agent reads a response that carries
// operator_recoveries, and this agent reads the field when it is there.
func TestClientDecoderIgnoresUnknownResponseFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"server_time":"2030-01-01T00:00:00Z","commands":[],"cleanup_results":[],"a_field_from_the_future":{"x":1},
			"operator_recoveries":[{"attempt_id":"a","node_id":"n","worker_id":"w","lease_epoch":2,"confirmed_at":"2030-01-01T00:00:00Z","unknown":1}]}`))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c.SetCredentials("n", "secret")
	resp, err := c.Heartbeat(context.Background(), nodeproto.NodeHeartbeatRequest{ProtocolVersion: nodeproto.ProtocolVersion})
	if err != nil || len(resp.OperatorRecoveries) != 1 || resp.OperatorRecoveries[0].LeaseEpoch != 2 {
		t.Fatalf("%+v %v", resp, err)
	}
}
