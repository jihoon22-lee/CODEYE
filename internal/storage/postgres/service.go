package postgres

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// Settings of the shared service (docs/SECURITY.md#서버-경로-접근): legacy
// source listings, approved providers, and the analysis offer for each run.

// rootAllowedSQL is the one predicate "user $u may use source root r": a
// grant for the user, or the root is open to everyone. The legacy root list
// keeps this filter so it does not reveal private server paths.
// $1 is the root column or parameter, $2 the user.
func rootAllowedSQL(root, user string) string {
	return "(EXISTS(SELECT 1 FROM source_root_grants g WHERE g.source_root_id=" + root + " AND g.user_id=" + user + ")" +
		" OR EXISTS(SELECT 1 FROM source_root_everyone e WHERE e.source_root_id=" + root + "))"
}

// AddSourceRootBy registers a server folder as a source root (an
// administrator, or the operator CLI). path must be an absolute, clean,
// existing directory; label defaults to the folder name. The audit row keeps
// only the label.
func (s *Store) AddSourceRootBy(ctx context.Context, by Principal, label, path string) (SourceRootRecord, error) {
	if path == "" || len(path) > 4096 || !utf8.ValidString(path) || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return SourceRootRecord{}, domain.ErrInvalid
	}
	if strings.TrimSpace(label) == "" {
		label = filepath.Base(path)
		if label == string(filepath.Separator) || label == "." || label == "" {
			label = path
		}
	}
	clean, ok := cleanLabel(label, 100)
	if !ok {
		return SourceRootRecord{}, domain.ErrInvalid
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return SourceRootRecord{}, ErrFolderMissing
	}
	r := SourceRootRecord{ID: domain.NewID(), Label: clean, Path: path}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return false, err
		}
		var taken bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM source_roots WHERE label=$1 OR path=$2)", r.Label, path).Scan(&taken); err != nil {
			return false, err
		}
		if taken {
			return false, domain.ErrConflict
		}
		if _, err := tx.Exec(ctx, "INSERT INTO source_roots(id,label,path) VALUES($1,$2,$3)", r.ID, r.Label, path); err != nil {
			return false, err
		}
		return true, writeAudit(ctx, tx, principalAudit(by, AuditSourceRootAdded).target("source_root", r.ID).with(map[string]any{"label": r.Label}))
	})
	return r, err
}

// ErrFolderMissing: the path is not an existing directory.
var ErrFolderMissing = errors.New("the folder does not exist or is not a directory")

// SetSourceRootEveryone opens root to every user (everyone true) or closes it
// again; the per-user grants are unchanged. Setting the current value writes
// no audit row.
func (s *Store) SetSourceRootEveryone(ctx context.Context, by Principal, root string, everyone bool) error {
	if !validIDs(root) {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return false, err
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM source_roots WHERE id=$1)", root).Scan(&exists); err != nil {
			return false, err
		}
		if !exists {
			return false, domain.ErrNotFound
		}
		q := "DELETE FROM source_root_everyone WHERE source_root_id=$1"
		if everyone {
			q = "INSERT INTO source_root_everyone(source_root_id) VALUES($1) ON CONFLICT DO NOTHING"
		}
		tag, err := tx.Exec(ctx, q, root)
		if err != nil || tag.RowsAffected() == 0 {
			return false, err
		}
		return true, writeAudit(ctx, tx, principalAudit(by, AuditSourceRootEveryone).target("source_root", root).with(map[string]any{"everyone": everyone}))
	})
	return err
}

// AddProviderBy approves an HTTPS Git host (an administrator): github.com is
// kind github, any other host ghes. created is false when the host was
// already approved (no second row, no audit row).
func (s *Store) AddProviderBy(ctx context.Context, by Principal, host string) (Provider, bool, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	if domain.ValidateHost(host) != nil {
		return Provider{}, false, domain.ErrInvalid
	}
	kind := "ghes"
	if host == "github.com" {
		kind = "github"
	}
	type result struct {
		p       Provider
		created bool
	}
	res, err := transaction(ctx, s, func(tx pgx.Tx) (result, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return result{}, err
		}
		var p Provider
		err := tx.QueryRow(ctx, "SELECT id::text,kind,host,coalesce(api_url,'') FROM providers WHERE host=$1 ORDER BY kind LIMIT 1", host).Scan(&p.ID, &p.Kind, &p.Host, &p.APIURL)
		if err == nil {
			return result{p: p}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return result{}, err
		}
		p = Provider{ID: domain.NewID(), Kind: kind, Host: host}
		if _, err := tx.Exec(ctx, "INSERT INTO providers(id,kind,host) VALUES($1,$2,$3)", p.ID, kind, host); err != nil {
			return result{}, err
		}
		return result{p: p, created: true}, writeAudit(ctx, tx, principalAudit(by, AuditProviderAdded).target("provider", p.ID).with(map[string]any{"kind": kind, "host": truncateAudit(host)}))
	})
	return res.p, res.created, err
}

// analysisOffer is what the service offers the runs user starts: an
// enabled administrator's runs get everything, other users' runs follow the
// service switches (whoever owns the project).
func analysisOffer(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, user string) (nodeproto.AnalysisOffer, error) {
	var admin bool
	if err := q.QueryRow(ctx, "SELECT is_admin AND disabled_at IS NULL FROM users WHERE id=$1", user).Scan(&admin); err != nil {
		return nodeproto.AnalysisOffer{}, err
	}
	if admin {
		return nodeproto.AnalysisOffer{ModelReview: true, BuildScripts: true}, nil
	}
	st, err := readServiceSettings(ctx, q)
	if err != nil {
		return nodeproto.AnalysisOffer{}, err
	}
	return nodeproto.AnalysisOffer{ModelReview: st.OthersModelReview, BuildScripts: st.OthersBuildScripts}, nil
}

// OfferFor is analysisOffer for the runs user would start (GET /setup).
func (s *Store) OfferFor(ctx context.Context, user string) (nodeproto.AnalysisOffer, error) {
	if !validIDs(user) {
		return nodeproto.AnalysisOffer{}, domain.ErrInvalid
	}
	o, err := analysisOffer(ctx, s.pool, user)
	return o, classify(err)
}

// ServiceSettings are the administrator's service-wide switches.
type ServiceSettings struct {
	// OthersModelReview: runs started by a user who is not an
	// administrator may send source to the model (default true).
	OthersModelReview bool
	// OthersBuildScripts: runs started by a user who is not an
	// administrator may run their build scripts as the service account
	// (default false).
	OthersBuildScripts bool
	// ScheduleSkipUnchanged is the default of every schedule that does not
	// choose: a scheduled run whose inputs equal its schedule's previous run
	// ends skipped instead of analysing (default true, A97).
	ScheduleSkipUnchanged bool
	// ScheduleSkipMaxAgeHours: a previous run whose report is older than
	// this is never a basis, so a schedule still analyses at least this
	// often (default 168, 1..8760).
	ScheduleSkipMaxAgeHours int
	UpdatedAt               time.Time
}

// Bounds of ServiceSettings.ScheduleSkipMaxAgeHours.
const (
	DefaultScheduleSkipMaxAgeHours = 168
	MaxScheduleSkipMaxAgeHours     = 8760
)

// ServiceSettingsPatch changes the given switches (nil keeps a value).
type ServiceSettingsPatch struct {
	MaxActiveAgents, MaxModelRequests     *int
	ReviewWorkflow                        *bool
	OthersModelReview, OthersBuildScripts *bool
	ScheduleSkipUnchanged                 *bool
	ScheduleSkipMaxAgeHours               *int
}

func readServiceSettings(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (ServiceSettings, error) {
	var st ServiceSettings
	err := q.QueryRow(ctx, "SELECT others_model_review,others_build_scripts,schedule_skip_unchanged,schedule_skip_max_age_hours,updated_at FROM service_settings WHERE id=1").
		Scan(&st.OthersModelReview, &st.OthersBuildScripts, &st.ScheduleSkipUnchanged, &st.ScheduleSkipMaxAgeHours, &st.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ServiceSettings{OthersModelReview: true, ScheduleSkipUnchanged: true, ScheduleSkipMaxAgeHours: DefaultScheduleSkipMaxAgeHours}, nil
	}
	st.UpdatedAt = st.UpdatedAt.UTC()
	return st, err
}

// GetServiceSettings reads the switches (any signed-in user may know them:
// they say what is available to whom).
func (s *Store) GetServiceSettings(ctx context.Context) (ServiceSettings, error) {
	st, err := readServiceSettings(ctx, s.pool)
	return st, classify(err)
}

// SetServiceSettings applies p (an administrator). An unchanged value writes
// no audit row.
func (s *Store) SetServiceSettings(ctx context.Context, by Principal, p ServiceSettingsPatch) (ServiceSettings, error) {
	return transaction(ctx, s, func(tx pgx.Tx) (ServiceSettings, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return ServiceSettings{}, err
		}
		cur, err := readServiceSettings(ctx, tx)
		if err != nil {
			return cur, err
		}
		next := cur
		detail := map[string]any{}
		if p.MaxActiveAgents != nil || p.MaxModelRequests != nil || p.ReviewWorkflow != nil {
			for _, n := range []*int{p.MaxActiveAgents, p.MaxModelRequests} {
				if n != nil && (*n < 0 || *n > 10000) {
					return cur, domain.ErrInvalid
				}
			}
			if _, err = changeScheduler(ctx, tx, nil, nil, p.MaxActiveAgents, p.MaxModelRequests, p.ReviewWorkflow, detail); err != nil {
				return cur, err
			}
		}
		if p.OthersModelReview != nil && *p.OthersModelReview != cur.OthersModelReview {
			next.OthersModelReview = *p.OthersModelReview
			detail["others_model_review"] = next.OthersModelReview
		}
		if p.OthersBuildScripts != nil && *p.OthersBuildScripts != cur.OthersBuildScripts {
			next.OthersBuildScripts = *p.OthersBuildScripts
			detail["others_build_scripts"] = next.OthersBuildScripts
		}
		if p.ScheduleSkipUnchanged != nil && *p.ScheduleSkipUnchanged != cur.ScheduleSkipUnchanged {
			next.ScheduleSkipUnchanged = *p.ScheduleSkipUnchanged
			detail["schedule_skip_unchanged"] = next.ScheduleSkipUnchanged
		}
		if h := p.ScheduleSkipMaxAgeHours; h != nil {
			if *h < 1 || *h > MaxScheduleSkipMaxAgeHours {
				return cur, domain.ErrInvalid
			}
			if *h != cur.ScheduleSkipMaxAgeHours {
				next.ScheduleSkipMaxAgeHours = *h
				detail["schedule_skip_max_age_hours"] = next.ScheduleSkipMaxAgeHours
			}
		}
		if len(detail) == 0 {
			return cur, nil
		}
		var updater any
		if !by.operator {
			updater = by.user
		}
		if err := tx.QueryRow(ctx, `INSERT INTO service_settings(id,others_model_review,others_build_scripts,schedule_skip_unchanged,schedule_skip_max_age_hours,updated_at,updated_by)
			VALUES(1,$1,$2,$3,$4,clock_timestamp(),$5)
			ON CONFLICT(id) DO UPDATE SET others_model_review=excluded.others_model_review,others_build_scripts=excluded.others_build_scripts,
				schedule_skip_unchanged=excluded.schedule_skip_unchanged,schedule_skip_max_age_hours=excluded.schedule_skip_max_age_hours,
				updated_at=excluded.updated_at,updated_by=excluded.updated_by
			RETURNING updated_at`, next.OthersModelReview, next.OthersBuildScripts, next.ScheduleSkipUnchanged, next.ScheduleSkipMaxAgeHours, updater).Scan(&next.UpdatedAt); err != nil {
			return cur, err
		}
		next.UpdatedAt = next.UpdatedAt.UTC()
		return next, writeAudit(ctx, tx, principalAudit(by, AuditServiceSettingsSet).target("service", "settings").with(detail))
	})
}

// RequireAdmin checks that by is an enabled administrator now (or the
// operator). It changes and records nothing: a local installation operation
// asks it before it starts working.
func (s *Store) RequireAdmin(ctx context.Context, by Principal) error {
	_, err := transaction(ctx, s, func(tx pgx.Tx) (struct{}, error) {
		return struct{}{}, requireAdmin(ctx, tx, by)
	})
	return err
}

// RecordLocalSettingsOperation authorizes and audits a local installation
// operation. Settings and probe work happen on the service machine outside
// the transaction. The audit row records no paths or provider details.
func (s *Store) RecordLocalSettingsOperation(ctx context.Context, by Principal, target, operation string) error {
	if !(target == "opencode" && (operation == "save" || operation == "probe") || target == "runtime_paths" && operation == "save") {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (struct{}, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return struct{}{}, err
		}
		detail := map[string]any{"kind": operation}
		return struct{}{}, writeAudit(ctx, tx, principalAudit(by, AuditServiceSettingsSet).target("service", target).with(detail))
	})
	return err
}
