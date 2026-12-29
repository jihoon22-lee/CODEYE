package analysis

import (
	"context"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// TakeWork blocks until all required resources are available. A caller
// schedules successors only after FinishWork returns. A missing queue
// is supported exclusively for jobs without a pinned revision.
type TakeWork func(context.Context, nodeproto.AgentWork) (FinishWork, error)

// FinishWork receives an outcome and a digest of the exact result. An
// uncertain cleanup has no publishable result and retains the lease.
type FinishWork func(outcome, digest string) error
