package stagedoc

import (
	"errors"
	"path"
	"strings"
)

// Preparation binds the reusable workspace to this attempt. It never
// contains paths on the node, environment values or executable instructions.
type Preparation struct {
	ID    string         `json:"id"`
	Units []PreparedUnit `json:"units"`
}
type PreparedUnit struct {
	Component string            `json:"component_id"`
	Root      string            `json:"root"`
	Manifests map[string]string `json:"manifests"`
	Commands  []string          `json:"commands"`
	State     string            `json:"state"`
}

// PreparedState describes only what these commands demonstrated.
// A successful command does not prove that a service is listening.
func PreparedState(ids []string, commands map[string]Command) string {
	if len(ids) == 0 {
		return "unverified"
	}
	ready, failed, missing := false, false, false
	for _, id := range ids {
		c, ok := commands[id]
		switch {
		case !ok:
			missing = true
		case c.Ready:
			ready = true
		case c.State == "exited" && c.ExitCode != nil:
			failed = failed || *c.ExitCode != 0
		default:
			missing = true
		}
	}
	switch {
	case failed:
		return "failed"
	case missing:
		return "unverified"
	case ready:
		return "started"
	default:
		return "executed"
	}
}

func (d Document) checkPreparation() error {
	p := d.Preparation
	if p == nil {
		return nil
	}
	if d.Revision == nil || d.Stage != "build" || !digestPattern.MatchString(p.ID) || p.Units == nil {
		return errors.New("invalid preparation")
	}
	commands := map[string]Command{}
	for _, c := range d.Commands {
		commands[c.ID] = c
	}
	seen := map[string]bool{}
	local := func(s string) bool {
		return s != "" && s != ".." && !strings.HasPrefix(s, "../") && !path.IsAbs(s) && !strings.ContainsAny(s, "\\:") && path.Clean(s) == s
	}
	for _, u := range p.Units {
		if u.Component == "" || seen[u.Component] || !local(u.Root) || u.Commands == nil || u.Manifests == nil || u.State != PreparedState(u.Commands, commands) {
			return errors.New("invalid build component")
		}
		seen[u.Component] = true
		for _, id := range u.Commands {
			if _, ok := commands[id]; !ok {
				return errors.New("missing preparation evidence")
			}
		}
		for name, digest := range u.Manifests {
			if !local(name) || !digestPattern.MatchString(digest) {
				return errors.New("invalid build input")
			}
		}
	}
	return nil
}
