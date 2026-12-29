package postgres

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// The scheduling lock serializes admissions. Take one count of outstanding
// reservations for the whole decision, including attempts awaiting recovery.
type reservationCounts struct {
	global, pool int64
	projects     map[string]int64
}

func countReservations(ctx context.Context, tx pgx.Tx, poolID string) (reservationCounts, error) {
	c := reservationCounts{projects: make(map[string]int64)}
	rows, err := tx.Query(ctx, `SELECT r.project_id::text,count(*) FILTER (WHERE r.analysis_revision IS NULL),count(*) FILTER(WHERE n.pool_id=$1)
		FROM capacity_reservations c JOIN nodes n ON n.id=c.node_id
		JOIN attempts a ON a.id=c.attempt_id JOIN runs r ON r.id=a.run_id
		WHERE c.released_at IS NULL GROUP BY r.project_id`, poolID)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var project string
		var count, inPool int64
		if err := rows.Scan(&project, &count, &inPool); err != nil {
			return c, err
		}
		c.projects[project] = count
		c.global += count
		c.pool += inPool
	}
	return c, rows.Err()
}

// Index each source capability by the nodes that can actually use it.
// The database can rule out a project revision once, before joining its
// queued runs. A pinned run needs the matching grant on the holder itself.
type candidateFilter struct {
	legacyFull, hasPeer bool
	sources             map[string][]string
	controllers         []string
	personal            bool
	full                []string
	offlineHosts        []string // nil allows all; empty permits no fresh Git fetch
}

func (f candidateFilter) empty() bool {
	return len(f.controllers) == 0 && len(f.sources) == 0
}

func (f *candidateFilter) add(n nodeView) {
	if !n.caps[nodeproto.AnalysisCapability(domain.ProfileStages)] {
		return
	}
	for capability, ok := range n.caps {
		if ok && strings.HasPrefix(capability, "analysis:peer-") {
			f.hasPeer = true
			break
		}
	}
	if n.caps[nodeproto.ControllerSourcesCapability] {
		f.controllers = append(f.controllers, n.id)
		f.personal = f.personal || n.personalFetcher()
		return
	}
	if f.sources == nil {
		f.sources = make(map[string][]string)
	}
	for capability, ok := range n.caps {
		root, local := strings.CutPrefix(capability, nodeproto.LocalSourceCapability(""))
		if ok && (local && n.roots[root] || strings.HasPrefix(capability, nodeproto.GitSourceCapability(""))) {
			f.sources[capability] = append(f.sources[capability], n.id)
		}
	}
}

func (f *candidateFilter) limits(ctx context.Context, active reservationCounts, projectLimit int64) {
	f.full = make([]string, 0)
	for id, count := range active.projects {
		if projectLimit > 0 && count >= projectLimit {
			f.full = append(f.full, id)
		}
	}
	if hosts, offline := ctx.Value(offlineGitHostsKey{}).([]string); offline {
		f.offlineHosts = make([]string, 0, len(hosts))
		for _, host := range hosts {
			if freshGitAllowed(ctx, host) {
				f.offlineHosts = append(f.offlineHosts, host)
			}
		}
	}
}

// RepositoryHost accepts HTTPS DNS hosts with an optional port. Only
// compare canonical ASCII hosts here. Unknown spellings reach scanCandidate
// and nodeView.eligible for the authoritative checks.
const candidateSourceSQL = `
	CROSS JOIN LATERAL (SELECT pr.config#>>'{source,kind}' AS kind,
		pr.config#>>'{source,source_root_id}' AS root,
		lower(split_part(pr.config#>>'{source,repository_url}','/',3) COLLATE "C") AS host) src
	CROSS JOIN LATERAL (SELECT CASE
		WHEN src.kind='local' THEN 'source:local:'||src.root
		WHEN src.kind='git' AND length(src.host)=octet_length(src.host) THEN 'source:git:'||src.host
		END AS capability) grant_key
	`

const candidateFilterSQL = `AND ((r.analysis_revision IS NULL AND NOT $11 AND r.project_id<>ALL($5::uuid[]))
	OR (r.analysis_revision IS NOT NULL AND $12))
	AND COALESCE(r.request->>'profile',$7::text)=$7
	AND (grant_key.capability IS NULL OR cardinality($6::uuid[])>0 OR $8::jsonb ? grant_key.capability)
	AND CASE
		WHEN r.snapshot_id IS NOT NULL THEN s.manifest_digest IS NOT NULL AND EXISTS (
			SELECT 1 FROM snapshot_locations sl WHERE sl.snapshot_id=r.snapshot_id
				AND (sl.node_id=ANY($6) OR ($8::jsonb->grant_key.capability) ? sl.node_id::text OR grant_key.capability IS NULL))
		WHEN src.kind='git' AND grant_key.capability IS NOT NULL THEN
			($9::text[] IS NULL OR src.host=ANY($9)) AND
			($10::boolean OR NOT EXISTS (SELECT 1 FROM user_git_credentials uc WHERE uc.user_id=p.owner_id AND uc.host=src.host))
		ELSE true END
	`
