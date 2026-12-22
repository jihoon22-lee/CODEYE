package run

import (
	"context"
	"errors"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
)

// repositorySettings reads and applies the repository's settings file of
// the attempt (docs/DECISIONS.md A114): the snapshot's .codeye.yml, or for
// a pull request the base commit's that the acquisition kept. requested is
// the run's scope. The record goes into the result manifest; the effect is
// nil when nothing of the file applies. A controller that does not read the
// record (an older release) gets neither: the run is analysed as before.
func (w *worker) repositorySettings(a *attempt, requested domain.Scope) (reposettings.Record, *reposettings.Applied) {
	if !a.job.RepositorySettings {
		return reposettings.Record{}, nil
	}
	in := reposettings.Input{Snapshot: a.snapshot, Requested: requested, Ignore: a.job.IgnoreRepositorySettings, Catalog: analyzerCatalog()}
	if pr := a.job.PullRequest; pr != nil {
		in.PullRequest, in.BaseSHA = true, pr.BaseSHA
	}
	rec, applied := reposettings.Make(in)
	if rec.Validate() != nil {
		// A record the controller would refuse: apply nothing, say why.
		w.log("warn", "repository_settings_unrecorded", "")
		return reposettings.Record{}, nil
	}
	return rec, applied
}

// recordExcludedModules puts the modules the plan of job leaves out for the
// settings (docs/DECISIONS.md A220) into the attempt's settings record, when
// the controller reads them. A handler that cannot tell them, or tells them
// wrongly, leaves the record as it was.
func (w *worker) recordExcludedModules(ctx context.Context, a *attempt, h analysis.Handler, job analysis.Job) {
	if !a.job.ExcludedModules || job.RepositorySettings == nil {
		return
	}
	modules, err := safeExcludedModules(ctx, h, job)
	rec := a.settings
	rec.ExcludedModules = modules
	if err != nil || rec.Validate() != nil {
		w.log("warn", "excluded_modules_unrecorded", "")
		return
	}
	a.settings = rec
}

func safeExcludedModules(ctx context.Context, h analysis.Handler, job analysis.Job) (modules []reposettings.ExcludedModule, err error) {
	defer func() {
		if recover() != nil {
			modules, err = nil, errors.New("handler_panic")
		}
	}()
	return analysis.ExcludedModulesOf(ctx, h, job)
}

// analyzerCatalog names this build's analyzers and their purposes, so a
// settings file can turn off rules of known analyzers only and never of
// the secrets analyzer.
func analyzerCatalog() reposettings.Catalog {
	c := reposettings.Catalog{}
	for _, a := range builtin.Analyzers() {
		c[a.ID] = a.Purpose
	}
	return c
}
