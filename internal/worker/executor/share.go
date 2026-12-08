package executor

import "path/filepath"

// preparedShare is a checked OpenCodeShare: resolved directories.
type preparedShare struct {
	mode     string
	dataHome string
	home     string
}

// checkShare validates the directories of a shared-login call (store: the XDG
// data home; home: the account's home). Both must be absolute, existing
// directories owned by the account the worker runs as. A data home must also
// stay clear of every protected root and of the call's own workspace,
// working directory and temporary parent: OpenCode writes its own records
// there, so it must not be where the source or the call's files are. The
// account's home is not compared: it is the account's own place by
// definition, and project config discovery stays off.
func checkShare(s *OpenCodeShare, workspace, dir, tempParent string, protected []string) (*preparedShare, *specError) {
	out := &preparedShare{mode: s.Mode}
	switch s.Mode {
	case LoginStore:
		if s.Home != "" {
			return nil, reject("invalid_opencode_share", "a store call carries a data home only")
		}
		root, why := shareDir(s.DataHome)
		if why != "" {
			return nil, reject("invalid_opencode_share", "data home: %s", why)
		}
		for _, other := range append([]string{workspace, dir, tempParent}, protected...) {
			if overlaps(root, other) {
				return nil, reject("opencode_data_overlaps_workspace", "the OpenCode data directory overlaps a protected source path or the call's own directories")
			}
		}
		out.dataHome = root
	case LoginHome:
		if s.DataHome != "" {
			return nil, reject("invalid_opencode_share", "a home call carries a home only")
		}
		home, why := shareDir(s.Home)
		if why != "" {
			return nil, reject("invalid_opencode_share", "home: %s", why)
		}
		out.home = home
	default:
		return nil, reject("invalid_opencode_share", "unknown login mode")
	}
	return out, nil
}

// shareDir resolves path to an existing directory the account owns; why is
// the reason it cannot be one.
func shareDir(path string) (resolved, why string) {
	if !filepath.IsAbs(path) {
		return "", "must be an absolute path"
	}
	resolved, err := resolveDir(path)
	if err != nil {
		return "", "is not an existing directory"
	}
	if !ownedByAccount(resolved) {
		return "", "is not owned by the service account"
	}
	return resolved, ""
}

// CheckShareDir says why path cannot be the data directory or the home of a
// shared OpenCode login ("" when it can): the check a call makes again when
// it starts.
func CheckShareDir(path string) string {
	_, why := shareDir(path)
	return why
}
