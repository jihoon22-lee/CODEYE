package analysis

import (
	"context"

	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
)

// ModuleExcluder is a handler that says which modules its plan of job
// leaves out because the repository settings exclude all their source.
type ModuleExcluder interface {
	ExcludedModules(ctx context.Context, job Job) ([]reposettings.ExcludedModule, error)
}

// ExcludedModulesOf are the excluded modules of h or of a handler h wraps;
// nil when none of them plans by module.
func ExcludedModulesOf(ctx context.Context, h Handler, job Job) ([]reposettings.ExcludedModule, error) {
	for range 16 {
		if e, ok := h.(ModuleExcluder); ok {
			return e.ExcludedModules(ctx, job)
		}
		u, ok := h.(Unwrapper)
		if !ok {
			return nil, nil
		}
		h = u.Unwrap()
	}
	return nil, nil
}
