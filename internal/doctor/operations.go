package doctor

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/backup"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/quota"
	"github.com/jihoon22-lee/CODEYE/internal/toolfind"
)

// Operations is the optional section of `codeye doctor --config` (docs/OPERATIONS.md
// §6): per-area storage use against the service quota, the newest backup's
// age and whether the start/stop state matches the running processes. It is
// absent without --config, so the base report is unchanged.
type Operations struct {
	Storage   []AreaStatus     `json:"storage"`
	Backup    BackupStatus     `json:"backup"`
	Processes ProcessesSummary `json:"processes"`
	// GitHub is each Git host's platform credential state (never the token);
	// absent when no host has a token source or a stored credential.
	GitHub []instance.GitHubCredentialState `json:"github,omitempty"`
	// TLS is the end date of the served certificate file (tls_cert); absent
	// without one.
	TLS *instance.CertificateStatus `json:"tls,omitempty"`
	// Retention is the configured periodic retention with its defaults
	// (doctor does not open the database: the sweeps' results are in
	// codeye status and the administrator's service tab).
	Retention instance.Retention `json:"retention"`
	// OpenCode is the model key the agent would pass and the service's copy
	// of the OpenCode executable.
	OpenCode *OpenCodeOperations `json:"opencode,omitempty"`
	// RetiredSettings are the configuration's settings that no longer do
	// anything (agent.model.roles, ...); absent without any.
	RetiredSettings []string `json:"retired_settings,omitempty"`
}

// OpenCodeOperations: Credential says whether the configured provider has a
// key CODEYE can read (OpenCode 2.x keeps `opencode auth login` keys in a
// database CODEYE does not read); Copy is absent without an executable.
type OpenCodeOperations struct {
	Credential instance.ModelCredentialState `json:"credential"`
	Copy       *toolfind.OpenCodeCopy        `json:"copy,omitempty"`
}

func openCodeOperations(cfg *instance.Config, menv instance.ModelEnv, res toolfind.Result) *OpenCodeOperations {
	layout := instance.Layout{Root: cfg.StateDir}
	return &OpenCodeOperations{
		Credential: instance.ModelCredential(cfg, layout, menv),
		Copy:       instance.OpenCodeCopyState(layout, instance.OpenCodeSource(cfg, menv), res),
	}
}

func (o *OpenCodeOperations) write(w io.Writer) error {
	if o == nil {
		return nil
	}
	c := o.Credential
	line := "model_key " + c.State
	if c.Provider != "" {
		line += " provider=" + c.Provider
	}
	if c.Source != "" {
		line += " source=" + c.Source
	}
	if c.Login != "" {
		line += " login=" + c.Login
	}
	if c.Reason != "" {
		line += " reason=" + c.Reason
	}
	if c.State == "opencode_login" {
		line += " (OpenCode keeps the key and CODEYE does not read it: whether a login is stored and still valid is shown only by codeye model probe)"
	}
	switch c.Reason {
	case instance.ReasonOpenCodeStoreNotRead:
		line += " (a key saved by `opencode auth login` of OpenCode 2.x is not read in the managed mode: set the provider's environment variable and run codeye up, write the model key file, or set agent.model.opencode_login to store)"
	case "no_key":
		line += " (set the provider's environment variable and run codeye up, or write the model key file)"
	}
	if _, err := fmt.Fprintln(w, line); err != nil {
		return err
	}
	if o.Copy != nil {
		if _, err := fmt.Fprintln(w, o.Copy.Text()); err != nil {
			return err
		}
	}
	return nil
}

// AreaStatus is one storage area. Bytes is measured by walking the area's
// directories now (doctor), which can differ from the enforcement basis.
type AreaStatus struct {
	Area           string  `json:"area"`
	Status         string  `json:"status"`
	Bytes          *int64  `json:"bytes"`
	LimitBytes     *int64  `json:"limit_bytes"`
	AvailableBytes *uint64 `json:"filesystem_available_bytes"`
	Incomplete     bool    `json:"incomplete"`
	Enforcement    string  `json:"enforcement"`
}

// BackupStatus is the newest complete backup set under backup_dir.
type BackupStatus struct {
	Status     string     `json:"status"`
	Latest     *string    `json:"latest"`
	CreatedAt  *time.Time `json:"created_at"`
	AgeSeconds *int64     `json:"age_seconds"`
}

// ProcessesSummary compares the process records with the live processes.
type ProcessesSummary struct {
	Status     string   `json:"status"`
	Controller string   `json:"controller"`
	Agent      string   `json:"agent"`
	Issues     []string `json:"issues"`
}

// Area statuses.
const (
	AreaWithinLimit = "within_limit"
	AreaOverLimit   = "over_limit"
	AreaNoLimit     = "no_limit"
	AreaUnmeasured  = "unmeasured"
)

// IssueOperationInProgress: a start/stop/backup/restore holds the service
// lock, so the state may be changing (same word as codeye status).
const IssueOperationInProgress = "operation_in_progress"

// backupStaleAfter: an older newest backup is reported "stale".
const backupStaleAfter = 7 * 24 * time.Hour

func operations(cfg *instance.Config, now time.Time) *Operations {
	layout := instance.Layout{Root: cfg.StateDir}
	ops := &Operations{Storage: []AreaStatus{}}
	l := quota.Layout{AgentStateDir: layout.AgentDir(), GoModCache: cfg.Agent.GoModCache, DependencyCache: cfg.Agent.DependencyCache(layout), LogDir: layout.LogDir(), ArtifactDir: layout.ArtifactDir()}
	for _, area := range quota.Areas {
		a := AreaStatus{Area: area, Status: AreaNoLimit, Enforcement: "claim_refusal_node_heartbeat"}
		if area == quota.Artifacts {
			a.Enforcement = "claim_refusal_database_accounting"
		}
		if limit := cfg.Quota.Limit(area); limit > 0 {
			a.LimitBytes = &limit
		}
		_, a.AvailableBytes = resources(existingParent(areaRoot(l, area)))
		u, err := quota.Measure(l, area)
		switch {
		case err != nil:
			a.Status = AreaUnmeasured
		default:
			b := u.Bytes
			a.Bytes, a.Incomplete = &b, u.Incomplete
			if a.LimitBytes != nil {
				a.Status = AreaWithinLimit
				if b >= *a.LimitBytes {
					a.Status = AreaOverLimit
				}
			}
		}
		ops.Storage = append(ops.Storage, a)
	}
	ops.Backup = backupStatus(cfg.BackupDir, now)
	ops.Retention = cfg.Retention.Effective()
	// Like codeye status: probe the agent lock (an agent without a record) only
	// while no start/stop/backup/restore holds the service lock.
	probe, busy := false, false
	if unlock, err := layout.Lock(); err == nil {
		probe = true
		defer unlock()
	} else if errors.Is(err, instance.ErrBusy) {
		busy = true
	}
	state := layout.Inspect(cfg.Listen, probe)
	ops.Processes = ProcessesSummary{Status: "consistent", Issues: append([]string{}, state.Issues...)}
	if busy {
		ops.Processes.Issues = append(ops.Processes.Issues, IssueOperationInProgress)
	}
	for _, p := range state.Processes {
		switch p.Role {
		case instance.RoleController:
			ops.Processes.Controller = p.State
		case instance.RoleAgent:
			ops.Processes.Agent = p.State
		}
	}
	if instance.Supported() != nil {
		ops.Processes.Status = "unsupported"
	} else if len(ops.Processes.Issues) > 0 {
		ops.Processes.Status = "inconsistent"
	}
	ops.GitHub = instance.GitHubCredentialStates(cfg)
	ops.TLS = instance.CertificateExpiry(cfg, now)
	ops.RetiredSettings = cfg.RetiredSettings()
	return ops
}

func areaRoot(l quota.Layout, area string) string {
	switch area {
	case quota.Logs:
		return l.LogDir
	case quota.Artifacts:
		return l.ArtifactDir
	}
	return l.AgentStateDir
}

// existingParent returns path or its nearest existing ancestor (statfs).
func existingParent(path string) string {
	for p := path; p != ""; p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return path
}

func backupStatus(dir string, now time.Time) BackupStatus {
	if dir == "" {
		return BackupStatus{Status: "not_configured"}
	}
	// A path that is not a directory is unreadable on every OS (Windows
	// reports reading a file as a directory as "not found").
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		return BackupStatus{Status: "unreadable"}
	}
	name, at, err := backup.Newest(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return BackupStatus{Status: "none"}
	case err != nil:
		return BackupStatus{Status: "unreadable"}
	}
	age := int64(now.Sub(at) / time.Second)
	st := BackupStatus{Status: "recent", Latest: &name, CreatedAt: &at, AgeSeconds: &age}
	if now.Sub(at) > backupStaleAfter {
		st.Status = "stale"
	}
	return st
}

func (o *Operations) write(w io.Writer) error {
	if o == nil {
		return nil
	}
	num := func(p *int64) string {
		if p == nil {
			return "-"
		}
		return strconv.FormatInt(*p, 10)
	}
	for _, a := range o.Storage {
		avail := "-"
		if a.AvailableBytes != nil {
			avail = strconv.FormatUint(*a.AvailableBytes, 10)
		}
		if _, err := fmt.Fprintf(w, "storage %-10s %-13s bytes=%s limit=%s fs_available=%s incomplete=%t\n", a.Area, a.Status, num(a.Bytes), num(a.LimitBytes), avail, a.Incomplete); err != nil {
			return err
		}
	}
	latest := "-"
	if o.Backup.Latest != nil {
		latest = *o.Backup.Latest
	}
	if _, err := fmt.Fprintf(w, "backup  %-24s latest=%s age_seconds=%s\n", o.Backup.Status, latest, num(o.Backup.AgeSeconds)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "retention mode=%s every=%dh older_than=%dd (results: codeye status)\n", o.Retention.Mode, o.Retention.EveryHours, o.Retention.OlderThanDays); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "processes %-22s controller=%s agent=%s issues=%s\n", o.Processes.Status, o.Processes.Controller, o.Processes.Agent, strings.Join(o.Processes.Issues, ",")); err != nil {
		return err
	}
	if o.TLS != nil {
		prefix := "tls "
		if o.TLS.State != instance.CertValid {
			prefix = "tls WARNING: "
		}
		if _, err := fmt.Fprintln(w, prefix+o.TLS.Text()); err != nil {
			return err
		}
	}
	if err := o.OpenCode.write(w); err != nil {
		return err
	}
	if line := instance.RetiredSettingsText(o.RetiredSettings); line != "" {
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	for _, g := range o.GitHub {
		line := fmt.Sprintf("github %s %s (%s)", g.Host, g.State, g.Source)
		if g.Reason != "" {
			line += " " + g.Reason
		}
		if g.TokenFile != "" {
			line += " token_file=" + g.TokenFile
		}
		if g.ConfigSource != "" {
			line += " config_replaces_at_start=" + g.ConfigSource
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}
