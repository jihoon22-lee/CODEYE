package reposettings

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Input is what the worker knows of a run when it reads the settings.
type Input struct {
	// Snapshot is the run's snapshot (its manifest and read-only copy).
	Snapshot source.Snapshot
	// Requested is the run's requested scope.
	Requested domain.Scope
	// Ignore is the project's ignore_repository_settings switch.
	Ignore bool
	// PullRequest marks a pull-request run: the file is the base commit's
	// (Snapshot.BaseSettings, nil when the acquisition recorded none) and
	// BaseSHA is the pinned base.
	PullRequest bool
	BaseSHA     string
	// Catalog names the analyzers of the build.
	Catalog Catalog
}

// Make reads, checks and applies the settings file of a run. The record is
// always complete; the effect is nil unless an entry applies (Active), so
// a run without a file, with an ignored, refused or unavailable one, or
// with one whose entries were all refused gets the job it got before the
// settings existed. The report builder takes the same decision from the
// record (Record.Applied, Active).
func Make(in Input) (Record, *Applied) {
	rec := Record{State: StateAbsent, Source: SourceHead, Exclude: []string{}, Include: []string{}, DisableRules: []Rule{}, Rejected: []Rejection{},
		IgnoredFiles: ignoredFiles(in.Snapshot.Manifest)}
	var raw []byte
	if in.PullRequest {
		rec.Source, rec.BaseSHA = SourceBase, in.BaseSHA
		head := headDigest(in.Snapshot)
		rec.HeadSHA256 = head
		b := in.Snapshot.BaseSettings
		if b == nil || b.BaseSHA != in.BaseSHA {
			b = &source.BaseSettings{State: source.BaseSettingsUnavailable, Reason: source.BaseSettingsNotRecorded}
		}
		rec.PullRequestChange = ChangeUnknown
		switch b.State {
		case source.BaseSettingsUnavailable:
			// A project that ignores the file does not depend on the base.
			if in.Ignore {
				rec.State = StateIgnored
				return rec, nil
			}
			rec.State, rec.Reason = StateUnavailable, b.Reason
			return rec, nil
		case source.BaseSettingsAbsent:
			rec.PullRequestChange = changeOf(false, "", head)
			return rec, nil
		case source.BaseSettingsNotRegular:
			rec.State, rec.Reason = StateRejected, ReasonNotRegularFile
			return rec, nil
		case source.BaseSettingsTooLarge:
			rec.State, rec.Reason = StateRejected, ReasonTooLarge
			return rec, nil
		}
		raw, rec.SHA256 = b.Content, b.SHA256
		rec.PullRequestChange = changeOf(true, b.SHA256, head)
	} else {
		var state, reason string
		raw, rec.SHA256, state, reason = readSnapshot(in.Snapshot)
		if state != "" {
			rec.State, rec.Reason = state, reason
			return rec, nil
		}
	}
	if in.Ignore {
		rec.State = StateIgnored
		return rec, nil
	}
	s, reason := Parse(raw, in.Catalog)
	if reason != "" {
		rec.State, rec.Reason = StateRejected, reason
		return rec, nil
	}
	s = Resolve(s, in.Requested, in.Snapshot.Manifest)
	rec.State = StateApplied
	rec.Exclude, rec.Include, rec.DisableRules, rec.Rejected = s.Exclude, s.Include, s.DisableRules, s.Rejected
	a := rec.Applied(in.Requested)
	rec.ExcludedFiles = a.CountExcluded(in.Snapshot.Manifest)
	if !a.Active() {
		return rec, nil
	}
	return rec, a
}

// Consistent reports a record that agrees with what the report builder
// sees itself: the pull-request pin (base runs exactly for a pull request,
// at its base SHA) and the snapshot manifest's settings file. A head
// record's state and digest must be the manifest entry's (absent exactly
// without an entry; applied and ignored only with the entry's digest); a
// base record's head digest must be the manifest's and its
// pull_request_change the one the two digests give.
func Consistent(r Record, m source.Manifest, pullRequest bool, baseSHA string) bool {
	if (r.Source == SourceBase) != pullRequest || pullRequest && r.BaseSHA != baseSHA {
		return false
	}
	head := headDigest(source.Snapshot{Manifest: m})
	if !pullRequest {
		present := slices.ContainsFunc(m.Entries, func(e source.Entry) bool { return e.Path == FileName })
		switch r.State {
		case StateAbsent:
			return !present
		case StateApplied, StateIgnored:
			return head != "" && r.SHA256 == head
		case StateRejected:
			return present && (r.SHA256 == "" || r.SHA256 == head)
		}
		return false
	}
	if r.HeadSHA256 != head {
		return false
	}
	switch {
	case r.SHA256 == "" && r.State != StateAbsent:
		// Unavailable, ignored without a readable base, or a base entry
		// that is not a regular file: nothing to compare.
		return r.PullRequestChange == ChangeUnknown
	case r.State == StateAbsent:
		return r.PullRequestChange == changeOf(false, "", head)
	}
	return r.PullRequestChange == changeOf(true, r.SHA256, head)
}

// changeOf is how a pull request changes the file: present at base,
// base digest ("" unknown), head digest ("" absent).
func changeOf(atBase bool, base, head string) string {
	switch {
	case !atBase && head == "":
		return ChangeUnchanged
	case !atBase || head == "":
		return ChangeChanged
	case base == "":
		return ChangeUnknown
	case base == head:
		return ChangeUnchanged
	}
	return ChangeChanged
}

// headDigest is the digest of the snapshot's settings file, "" when it has
// no readable one.
func headDigest(s source.Snapshot) string {
	for _, e := range s.Manifest.Entries {
		if e.Path == FileName && e.Kind == "file" && e.ExcludedReason == "" {
			return e.SHA256
		}
	}
	return ""
}

// readSnapshot reads the settings file of a snapshot: its bytes and
// digest, or the state ("absent", "rejected" with a reason) without them.
func readSnapshot(s source.Snapshot) ([]byte, string, string, string) {
	var entry *source.Entry
	for i := range s.Manifest.Entries {
		if s.Manifest.Entries[i].Path == FileName {
			entry = &s.Manifest.Entries[i]
			break
		}
	}
	switch {
	case entry == nil:
		return nil, "", StateAbsent, ""
	case entry.ExcludedReason == source.ExcludedFileSize:
		return nil, "", StateRejected, ReasonTooLarge
	case entry.Kind != "file" || entry.ExcludedReason != "" || entry.SHA256 == "" || entry.Size == nil:
		// A link, a submodule or a file the snapshot left out.
		return nil, "", StateRejected, ReasonNotRegularFile
	case *entry.Size > MaxFileBytes:
		return nil, "", StateRejected, ReasonTooLarge
	}
	root, err := os.OpenRoot(s.SnapshotDir)
	if err != nil {
		return nil, "", StateRejected, ReasonUnreadable
	}
	defer root.Close()
	f, err := root.Open(FileName)
	if err != nil {
		return nil, "", StateRejected, ReasonUnreadable
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	if err != nil || len(raw) > MaxFileBytes || digest != entry.SHA256 {
		return nil, "", StateRejected, ReasonUnreadable
	}
	return raw, digest, "", ""
}

// ignoredFiles are the other files named like the settings file: below the
// root, or .codeye.yaml anywhere. They are never read.
func ignoredFiles(m source.Manifest) []string {
	out := []string{}
	for _, e := range m.Entries {
		name := path.Base(e.Path)
		if (name == FileName || name == ".codeye.yaml") && e.Path != FileName && domain.ValidateEvidencePath(e.Path) == nil {
			out = append(out, e.Path)
		}
	}
	slices.Sort(out)
	if len(out) > MaxIgnoredFiles {
		out = out[:MaxIgnoredFiles]
	}
	return out
}
