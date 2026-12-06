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
//   - a copy that is missing or no longer matches its record (a take that
//     stopped between the copy and its record, a changed file) is taken
//     again only while the executable still has the SHA-256 the copy was
//     taken from (the same bytes, so the same release). If the executable
//     changed since, the record stays, the copy counts as unused (calls run
//     the configured executable with the opencode_copy_unused limitation)
//     and the output says to run `codeye up --refresh-opencode`.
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
	instance.TidyOpenCodeCopies(layout)
	rec, err := instance.ReadOpenCodeCopy(layout)
	var refreshErr error
	take := refresh || rec == nil || err != nil || rec.Status != instance.OpenCodeCopyKept
	if !take && instance.VerifyOpenCodeCopy(rec) != nil {
		// A kept copy that is missing or corrupt is taken again only from
		// the bytes it was taken from; another release is the operator's
		// choice (--refresh-opencode).
		take = instance.OpenCodeSourceIsRecorded(rec, source)
	}
	if take {
		got, err := instance.TakeOpenCodeCopy(ctx, layout, source)
		notRecorded := errors.Is(err, instance.ErrOpenCodeCopyNotRecorded)
		switch {
		case err == nil:
			fmt.Fprintf(out, "opencode: the service runs its copy of %s (OpenCode %s, sha256 %s) at %s\n",
				got.SourcePath, got.Version, short(got.SHA256), got.Path)
			return nil
		case got == nil || got.Status != instance.OpenCodeCopyKept:
			what := "could not keep a copy of " + source
			if notRecorded {
				what = "took a copy of " + source + " but could not write its record, so the copy was removed"
			}
			fmt.Fprintf(out, "opencode: %s (%v) - calls use %s directly and records carry %s\n",
				what, err, source, instance.LimOpenCodeCopyUnused)
			if refresh {
				return err
			}
			return nil
		case notRecorded:
			fmt.Fprintf(out, "opencode: a new copy of %s was taken but its record could not be written (%v); the new copy was removed\n", source, err)
		default:
			fmt.Fprintf(out, "opencode: no new copy of %s was taken (%v)\n", source, err)
		}
		// The record and the copy in use are as they were; what that copy's
		// state is follows.
		rec = got
		if refresh {
			refreshErr = err
		}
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

// exitRefreshFailed is the exit code of `codeye up --refresh-opencode` when
// the service runs but no new copy of OpenCode was taken.
const exitRefreshFailed = 5

// upExit is up's exit code: a refresh that took no new copy does not read as
// success, and is told apart from a service that did not start (1).
func upExit(code int, refreshFailed error) int {
	if code == 0 && refreshFailed != nil {
		return exitRefreshFailed
	}
	return code
}

func short(sum string) string {
	if len(sum) > 12 {
		return sum[:12]
	}
	return sum
}
