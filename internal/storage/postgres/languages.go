package postgres

import (
	"context"
	"regexp"

	"github.com/jackc/pgx/v5"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// MaxLanguageProjects bounds ProjectLanguages: it reads the latest report of
// at most this many projects (those with the newest reports).
const MaxLanguageProjects = 20

// maxLanguages bounds the answer; the ecosystems a report names are few.
const maxLanguages = 32

var languageName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// projectLanguagesSQL reads the latest published report of each unarchived
// project the actor owns or is a member of (newest reports first, $2 of
// them) and returns the ecosystems those reports name: in-scope modules of
// the environment section (what discovery found) and the language groups of
// the static analysis section (what the analyzers covered). "any" (the
// cross-language tools) is not a language. A report without either list
// adds nothing.
const projectLanguagesSQL = `WITH latest AS (
	SELECT lp.run_id,lp.revision FROM projects p
	JOIN LATERAL (SELECT run_id,revision,created_at FROM reports WHERE project_id=p.id ORDER BY created_at DESC,run_id DESC,revision DESC LIMIT 1) lp ON true
	WHERE p.deleted_at IS NULL AND p.archived_at IS NULL
		AND (p.owner_id=$1 OR EXISTS (SELECT 1 FROM project_members m WHERE m.project_id=p.id AND m.user_id=$1))
	ORDER BY lp.created_at DESC LIMIT $2
), docs AS (
	SELECT convert_from(r.body,'UTF8')::jsonb AS d FROM latest l JOIN reports r ON r.run_id=l.run_id AND r.revision=l.revision
)
SELECT DISTINCT eco FROM (
	SELECT m->>'ecosystem' AS eco FROM docs,
		jsonb_array_elements(CASE WHEN jsonb_typeof(d#>'{environment,modules}')='array' THEN d#>'{environment,modules}' ELSE '[]'::jsonb END) m
		WHERE m->>'in_scope'='true'
	UNION
	SELECT g->>'ecosystem' FROM docs,
		jsonb_array_elements(CASE WHEN jsonb_typeof(d#>'{static_analysis,languages}')='array' THEN d#>'{static_analysis,languages}' ELSE '[]'::jsonb END) g
) x WHERE eco IS NOT NULL AND eco<>'any' ORDER BY eco`

// ProjectLanguages returns the ecosystems (go, python, javascript, java,
// cpp, rust, …) that the latest published reports of the actor's readable,
// unarchived projects name, sorted and distinct: empty when none of them has
// a report. Only structured report fields are read, never model text.
func (s *Store) ProjectLanguages(ctx context.Context, actor string) ([]string, error) {
	if !validIDs(actor) {
		return nil, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) ([]string, error) {
		rows, err := tx.Query(ctx, projectLanguagesSQL, actor, MaxLanguageProjects)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var eco string
			if err := rows.Scan(&eco); err != nil {
				return nil, err
			}
			if languageName.MatchString(eco) && len(out) < maxLanguages {
				out = append(out, eco)
			}
		}
		return out, rows.Err()
	})
}
