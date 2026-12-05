package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// keepOpenCodeCopy is the OpenCode step of `codeye up` and `codeye start`
// (docs/OPERATIONS.md#opencode-판-고정). The service runs its own verified
// copy of the configured executable:
//   - without a copy (or after a copy that failed), it takes one when the
//     executable answers --version with an OpenCode release;
//   - with a copy, it never follows a changed executable on its own: it says
//     that the executable changed and keeps the copy, unless refresh
//     (`codeye up --refresh-opencode`) asks for a new copy;
//   - a copy that is missing or no longer matches its record is not used and
//     not replaced: calls run the configured executable with the
//     opencode_copy_unused limitation until the operator refreshes.
//
// Taking a first copy that fails leaves the service on the configured
// executable with that limitation, and the next up or start tries again
// (there is no pinned executable to protect, and the check is cheap). A
// refresh that fails keeps the copy in use and its record untouched; the
// error is returned so that `up --refresh-opencode` exits with an error.
// Nothing is downloaded.
func keepOpenCodeCopy(ctx context.Context, cfg *instance.Config, layout instance.Layout, refresh bool, out io.Writer) error {
	// The executable is found without resolving the model: a first up whose
	// key is still only in the environment takes its copy too.
	source := instance.OpenCodeSource(cfg, instanceModelEnv())
	if source == "" {
		if refresh {
			fmt.Fprintln(out, "opencode: no OpenCode executable is configured or found; nothing to refresh")
			return errors.New("no OpenCode executable is configured or found")
		}
		return nil
	}
	rec, err := instance.ReadOpenCodeCopy(layout)
	var refreshErr error
	if refresh || rec == nil || err != nil || rec.Status != instance.OpenCodeCopyKept {
		got, err := instance.TakeOpenCodeCopy(ctx, layout, source)
		switch {
		case err == nil:
			fmt.Fprintf(out, "opencode: the service runs its copy of %s (OpenCode %s, sha256 %s) at %s\n",
				got.SourcePath, got.Version, short(got.SHA256), got.Path)
			return nil
		case got == nil || got.Status != instance.OpenCodeCopyKept:
			fmt.Fprintf(out, "opencode: could not keep a copy of %s (%v) - calls use it directly and records carry %s\n",
				source, err, instance.LimOpenCodeCopyUnused)
			if refresh {
				return err
			}
			return nil
		}
		// A refresh that failed: the copy in use and its record are as they
		// were; what that copy's state is follows.
		fmt.Fprintf(out, "opencode: no new copy of %s was taken (%v)\n", source, err)
		rec, refreshErr = got, err
	}
	switch use := instance.UseOpenCodeCopy(layout, source); {
	case use.Unused:
		fmt.Fprintf(out, "opencode: the copy is not used (%s) - calls run %s with %s; `codeye up --refresh-opencode` takes a new copy\n",
			use.Why, use.Executable, instance.LimOpenCodeCopyUnused)
	default:
		changed, now := instance.OpenCodeSourceChanged(rec)
		if !changed {
			fmt.Fprintf(out, "opencode: the service runs its copy (OpenCode %s, sha256 %s)\n", rec.Version, short(rec.SHA256))
			return refreshErr
		}
		what := "changed (sha256 " + short(now) + ")"
		if now == "missing" {
			what = "is gone"
		}
		fmt.Fprintf(out, "opencode: %s %s since the copy was taken; the service keeps its copy (OpenCode %s, sha256 %s) - `codeye up --refresh-opencode` copies the new one after its version check\n",
			rec.SourcePath, what, rec.Version, short(rec.SHA256))
	}
	return refreshErr
}

func short(sum string) string {
	if len(sum) > 12 {
		return sum[:12]
	}
	return sum
}
