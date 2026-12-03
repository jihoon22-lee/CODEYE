package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// MaxLanguageProjects bounds ProjectLanguages: it looks at the latest report of
// at most this many projects (those with the newest reports).
const MaxLanguageProjects = 20

// MaxLanguageReportBytes bounds the report bodies ProjectLanguages reads. A
// larger report is not read and adds nothing (its languages are then simply
// unknown to the tools screen); reports of this size are rare and reading them
// on every open of a screen would cost more than the ordering is worth.
const MaxLanguageReportBytes = 8 << 20

// maxLanguages bounds the answer; the ecosystems a report names are few.
const maxLanguages = 32

// languageCacheEntries bounds the in-process memory of decoded reports.
const languageCacheEntries = 1024

var languageName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// readableProjectSQL is the condition "the actor ($1) may read project p": its
// owner or a member. Listing projects and the languages of the actor's projects
// share it so the two cannot drift apart.
const readableProjectSQL = `(p.owner_id=$1 OR EXISTS (SELECT 1 FROM project_members m WHERE m.project_id=p.id AND m.user_id=$1))`

// latestReportsSQL selects the latest published report of each unarchived
// project the actor may read, newest reports first ($2 of them), with the size
// of its body (not the body).
const latestReportsSQL = `SELECT lp.run_id::text,lp.revision,lp.size FROM projects p
	JOIN LATERAL (SELECT run_id,revision,created_at,octet_length(body) AS size FROM reports WHERE project_id=p.id
		ORDER BY created_at DESC,run_id DESC,revision DESC LIMIT 1) lp ON true
	WHERE p.deleted_at IS NULL AND p.archived_at IS NULL AND ` + readableProjectSQL + `
	ORDER BY lp.created_at DESC LIMIT $2`

// reportRef names one published report; run and revision fix its content.
type reportRef struct {
	RunID    string
	Revision int
	Size     int64
}

// languageCache remembers the languages decoded from a report. Reports never
// change, so an entry stays right forever; the cache only saves reading the
// body again and nothing depends on it (another controller process simply has
// its own). When full it starts over.
type languageCache struct {
	mu      sync.Mutex
	entries map[reportRef][]string
}

func (c *languageCache) get(r reportRef) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[r]
	return v, ok
}

func (c *languageCache) put(r reportRef, v []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= languageCacheEntries {
		c.entries = map[reportRef][]string{}
	}
	c.entries[r] = v
}

// ProjectLanguages returns the ecosystems (go, python, javascript, java, cpp,
// rust, …) that the latest published reports of the actor's readable,
// unarchived projects name, sorted and distinct: empty when none of them has a
// report. Only two structured report fields are read, never model text: the
// in-scope modules of the environment section (what discovery found) and the
// language groups of the static analysis section (what the analyzers
// covered); "any" (the cross-language tools) is not a language. A report that
// is too large or does not decode adds nothing.
func (s *Store) ProjectLanguages(ctx context.Context, actor string) ([]string, error) {
	if !validIDs(actor) {
		return nil, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) ([]string, error) {
		rows, err := tx.Query(ctx, latestReportsSQL, actor, MaxLanguageProjects)
		if err != nil {
			return nil, err
		}
		var refs []reportRef
		for rows.Next() {
			var r reportRef
			if err := rows.Scan(&r.RunID, &r.Revision, &r.Size); err != nil {
				rows.Close()
				return nil, err
			}
			refs = append(refs, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		read := func(r reportRef) ([]byte, error) {
			var body []byte
			var digest string
			err := tx.QueryRow(ctx, "SELECT body,body_sha256 FROM reports WHERE run_id=$1 AND revision=$2", r.RunID, r.Revision).Scan(&body, &digest)
			if err == nil && report.CheckStoredDigest(body, digest) != nil {
				// A body that no longer matches its digest adds no language,
				// as one that does not decode.
				return nil, nil
			}
			return body, err
		}
		return languagesOf(refs, read, &s.languages)
	})
}

// languagesOf merges the languages of refs, reading (through read) only the
// bodies the cache does not hold and that are not too large. A body that does
// not decode adds nothing and is remembered as such; a failed read is an error
// (the caller then has no language information at all).
func languagesOf(refs []reportRef, read func(reportRef) ([]byte, error), cache *languageCache) ([]string, error) {
	seen := map[string]bool{}
	for _, r := range refs {
		langs, ok := cache.get(r)
		if !ok {
			langs = nil
			if r.Size <= MaxLanguageReportBytes {
				body, err := read(r)
				if err != nil {
					return nil, err
				}
				langs = reportLanguages(body)
			}
			cache.put(r, langs)
		}
		for _, l := range langs {
			seen[l] = true
		}
	}
	out := make([]string, 0, len(seen))
	for l := range seen {
		out = append(out, l)
	}
	sort.Strings(out)
	if len(out) > maxLanguages {
		out = out[:maxLanguages]
	}
	return out, nil
}

// reportLanguages decodes only the two fields it needs from a report body;
// other fields are skipped without being kept. A body that is not a JSON
// object (or has those fields in another shape) gives nothing.
func reportLanguages(body []byte) []string {
	var doc struct {
		Environment *struct {
			Modules []struct {
				Ecosystem string `json:"ecosystem"`
				InScope   bool   `json:"in_scope"`
			} `json:"modules"`
		} `json:"environment"`
		StaticAnalysis *struct {
			Languages []struct {
				Ecosystem *string `json:"ecosystem"`
			} `json:"languages"`
		} `json:"static_analysis"`
	}
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&doc); err != nil {
		return nil
	}
	var out []string
	add := func(eco string) {
		if eco != "any" && languageName.MatchString(eco) {
			out = append(out, eco)
		}
	}
	if doc.Environment != nil {
		for _, m := range doc.Environment.Modules {
			if m.InScope {
				add(m.Ecosystem)
			}
		}
	}
	if doc.StaticAnalysis != nil {
		for _, l := range doc.StaticAnalysis.Languages {
			if l.Ecosystem != nil {
				add(*l.Ecosystem)
			}
		}
	}
	return out
}
