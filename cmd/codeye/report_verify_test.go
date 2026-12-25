package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/migrations"
)

// pinnedBody is a stored revision of the report package's pinned examples,
// as the database holds it (demo false).
func pinnedBody(t testing.TB, builder, name string) []byte {
	t.Helper()
	f, err := os.Open("../../internal/report/testdata/builder" + builder + "/" + name + ".gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["demo"] = false
	if raw, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	return raw
}

type seededReport struct {
	id, builder string
}

// policySecret is a value today's secret patterns flag.
const policySecret = `password = "abcdefghijklmnop"`

// seedStoredReports stores the pinned revisions of builders 28 to 31 as
// revisions of one run, plus a revision whose body is a valid JSON document
// with a stored digest that fails read-time validation (an unknown status),
// one that is not a report at all, and one that opens but whose first
// document contract quotes a value today's secret patterns flag. The run and its attempt come from the
// store API; the rows are inserted directly because the publisher allows one
// report per attempt, and the table's own checks (digest, immutability)
// still apply.
func seedStoredReports(t *testing.T, pool *pgxpool.Pool) (project string, reports []seededReport, corrupt, foreign, policy string) {
	t.Helper()
	project, insert := reportInserter(t, pool)
	for _, builder := range []string{"28", "29", "30", "31"} {
		for _, name := range []string{"report.json", "report-slices.json", "report-pull-request.json"} {
			reports = append(reports, seededReport{insert(builder, pinnedBody(t, builder, name)), builder})
		}
	}
	var m map[string]any
	if err := json.Unmarshal(pinnedBody(t, "31", "report.json"), &m); err != nil {
		t.Fatal(err)
	}
	m["status"] = "done"
	bad, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	corrupt = insert("31", bad)
	foreign = insert("30", []byte(`{"not":"a report"}`))
	if err := json.Unmarshal(pinnedBody(t, "31", "report.json"), &m); err != nil {
		t.Fatal(err)
	}
	docs := m["documents"].(map[string]any)
	statement := docs["contracts"].([]any)[0].(map[string]any)["statement"].(string) + " " + policySecret
	docs["contracts"].([]any)[0].(map[string]any)["statement"] = statement
	docs["comparisons"].([]any)[0].(map[string]any)["statement"] = statement
	quoted, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	policy = insert("31", quoted)
	return project, reports, corrupt, foreign, policy
}

func reportInserter(t *testing.T, pool *pgxpool.Pool) (string, func(string, []byte) string) {
	t.Helper()
	ctx := context.Background()
	s, err := openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	user, err := s.CreateUserNamed(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.AddSourceRoot(ctx, "work", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.GrantSourceRoot(ctx, root.ID, user); err != nil {
		t.Fatal(err)
	}
	p, err := s.RegisterProject(ctx, user, postgres.ProjectRegistration{Source: domain.Source{Kind: domain.SourceLocal, SourceRootID: root.ID, RelativePath: "."}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.Enqueue(ctx, user, p.ID, "k1", json.RawMessage(`{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`))
	if err != nil {
		t.Fatal(err)
	}
	token, secret, worker := domain.NewID(), domain.NewID(), domain.NewID()
	if _, err := s.IssueEnrollmentToken(ctx, "default", []string{root.ID}, domain.Digest([]byte(token)), time.Hour); err != nil {
		t.Fatal(err)
	}
	node, err := s.EnrollNode(ctx, postgres.Enrollment{TokenSHA256: domain.Digest([]byte(token)), SecretSHA256: domain.Digest([]byte(secret)), Name: "n1", OS: "linux", Arch: "amd64", Protocol: "0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.NodeHeartbeat(ctx, node.ID, nodeproto.NodeHeartbeatRequest{ProtocolVersion: "0.1",
		Capabilities:    []string{nodeproto.AnalysisCapability("stages"), nodeproto.LocalSourceCapability(root.ID)},
		Capacity:        nodeproto.Capacity{CPUCores: 8, MemoryAvailableBytes: 16 << 30, DiskAvailableBytes: 100 << 30},
		ObservedWorkers: []nodeproto.ObservedWorker{{ID: worker, State: "idle"}}, CleanupReports: []nodeproto.CleanupReport{}}); err != nil {
		t.Fatal(err)
	}
	claim, err := s.ClaimAttempt(ctx, node.ID, worker, domain.NewID())
	if err != nil || claim.Response == nil {
		t.Fatalf("no claim: %v", err)
	}
	revision := 0
	insert := func(builder string, body []byte) string {
		t.Helper()
		revision++
		id := domain.NewID()
		if _, err := pool.Exec(ctx, `INSERT INTO reports(id,project_id,run_id,revision,attempt_id,lease_epoch,input_digest,schema_version,builder_version,status,quality_verdict,body,body_sha256)
			VALUES($1,$2,$3,$4,$5,$6,$7,'0.1',$8,'partial','inconclusive',$9,$10)`,
			id, p.ID, run.ID, revision, claim.Response.Lease.AttemptID, claim.Response.Lease.LeaseEpoch, domain.Digest([]byte(id)), builder, body, domain.Digest(body)); err != nil {
			t.Fatal(err)
		}
		return id
	}
	return p.ID, insert
}

// checkVerifySchema compares the output's fields with
// schemas/report-verify.schema.json (scripts/validate_bundle.py validates the
// example against it): every required field is there and no other appears.
func checkVerifySchema(t *testing.T, out []byte) {
	t.Helper()
	raw, err := os.ReadFile("../../schemas/report-verify.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	type object struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
		Items      *object                    `json:"items"`
	}
	var schema object
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	var builders object
	if err := json.Unmarshal(schema.Properties["builders"], &builders); err != nil {
		t.Fatal(err)
	}
	same := func(what string, s object, doc map[string]json.RawMessage) {
		for _, k := range s.Required {
			if _, ok := doc[k]; !ok {
				t.Errorf("%s lacks %s", what, k)
			}
		}
		for k := range doc {
			if _, ok := s.Properties[k]; !ok {
				t.Errorf("%s has %s, which the schema does not", what, k)
			}
		}
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	same("output", schema, doc)
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(doc["builders"], &items); err != nil {
		t.Fatal(err)
	}
	for _, b := range items {
		same("builder", *builders.Items, b)
	}
}

func auditRows(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM audit_events").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Exercise a structured analysis with many tables independently of the
// database and the large-string fixture in the operator benchmark.
func BenchmarkVerifyAnalysisReport(b *testing.B) {
	body := pinnedBody(b, "44", "report-stages.json")
	rec := postgres.ReportRecord{Body: body, BodySHA256: domain.Digest(body)}
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		if reason, format, _ := checkRevision(rec); reason != "" {
			b.Fatalf("verify %s: %s", format, reason)
		}
	}
}

func TestVerifyExportPairs(t *testing.T) {
	if len(verifyExports) != 12 {
		t.Fatalf("got %d export combinations", len(verifyExports))
	}
	for i, ex := range verifyExports {
		text := ex.format == report.FormatMarkdown || ex.format == report.FormatHTML
		if !slices.Contains(report.Formats, ex.format) || !report.ValidDetail(ex.detail) ||
			(!text && ex.detail != report.DetailSummary) || slices.Contains(verifyExports[:i], ex) {
			t.Fatalf("invalid or duplicate export at %d: %+v", i, ex)
		}
		if ex.format == report.FormatMarkdown {
			next := ex
			next.format = report.FormatHTML
			if i+1 == len(verifyExports) || verifyExports[i+1] != next {
				t.Fatalf("missing matching HTML export after %+v", ex)
			}
		}
	}
}

// TC-604..TC-608, TC-613: codeye report verify opens every stored revision
// of builders 28 to 31 through the API's read path, reports the corrupted
// ones with a reason code and exits 1, counts the opened revision today's
// content policy would refuse (by code, never the matched text) without
// failing it unless --strict-policy, writes nothing, resumes after an ID and
// prints no report content.
func TestReportVerify(t *testing.T) {
	pool, _ := isolatedStore(t)
	project, reports, corrupt, foreign, policy := seedStoredReports(t, pool)
	before := auditRows(t, pool)

	code, out, stderr := cli(t, "report", "verify", "--format", "json")
	if code != verifyFailures {
		t.Fatalf("exit %d, want %d: %s %s", code, verifyFailures, out, stderr)
	}
	var res verifyResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	checkVerifySchema(t, []byte(out))
	if res.Outcome != "failures" || res.Verified != 15 || res.Opened != 13 || res.Failed != 2 || !res.Complete || res.Schema.State != "current" ||
		res.ReportBuilder != report.BuilderVersion || len(res.Builders) != 4 || res.PolicyRefused != 1 || res.StrictPolicy {
		t.Fatalf("result %+v", res)
	}
	want := map[string][3]int{"28": {3, 3, 0}, "29": {3, 3, 0}, "30": {4, 3, 1}, "31": {5, 4, 1}}
	for _, b := range res.Builders {
		if w := want[b.BuilderVersion]; [3]int{b.Count, b.Opened, b.Failed} != w {
			t.Errorf("builder %s: %+v", b.BuilderVersion, b)
		}
	}
	failures := map[string]string{}
	for _, b := range res.Builders {
		for _, f := range b.Failures {
			failures[f.ReportID] = f.Reason
		}
	}
	if failures[corrupt] != reasonInvalid || failures[foreign] != reasonNotAReport || len(failures) != 2 {
		t.Fatalf("failures %v", failures)
	}
	for _, b := range res.Builders {
		p := b.Policy
		if b.BuilderVersion != "31" {
			if p.Refused != 0 || len(p.Codes) != 0 || len(p.Revisions) != 0 {
				t.Errorf("builder %s policy %+v", b.BuilderVersion, p)
			}
			continue
		}
		if p.Refused != 1 || p.Codes[report.PolicySecretInText] != 1 || len(p.Codes) != 1 || len(p.Revisions) != 1 || p.Revisions[0].ReportID != policy ||
			!slices.Equal(p.Revisions[0].Codes, []string{report.PolicySecretInText}) || p.RevisionsTruncated {
			t.Errorf("builder 31 policy %+v", p)
		}
	}
	// Nothing of the reports themselves reaches the output.
	for _, secret := range []string{"\"findings\"", "review_investigate", "impact", "excerpt", "abcdefghijklmnop"} {
		if strings.Contains(out, secret) {
			t.Fatalf("the output carries report content (%s)", secret)
		}
	}
	if got := auditRows(t, pool); got != before {
		t.Fatalf("verify wrote %d audit rows", got-before)
	}

	// The text form names the failed revisions and their reasons.
	code, out, _ = cli(t, "report", "verify", "--project", project)
	if code != verifyFailures || !strings.Contains(out, corrupt) || !strings.Contains(out, "invalid") || !strings.Contains(out, "not_a_report") ||
		!strings.Contains(out, "verified 15, opened 13, failed 2, refused by today's content policy 1 (informational") ||
		!strings.Contains(out, "policy  report "+policy) || !strings.Contains(out, report.PolicySecretInText) || strings.Contains(out, "abcdefghijklmnop") {
		t.Fatalf("text: %d %q", code, out)
	}

	// Resumable: a limited walk names where it stopped, and continuing from
	// there reads the rest exactly once.
	ids := []string{corrupt, foreign, policy}
	for _, r := range reports {
		ids = append(ids, r.id)
	}
	slices.Sort(ids)
	code, out, _ = cli(t, "report", "verify", "--limit", "5", "--format", "json")
	var first verifyResult
	if err := json.Unmarshal([]byte(out), &first); err != nil || first.Verified != 5 || first.Complete || first.LastReportID == nil || *first.LastReportID != ids[4] {
		t.Fatalf("first page: %d %s", code, out)
	}
	_, out, _ = cli(t, "report", "verify", "--after", *first.LastReportID, "--format", "json")
	var rest verifyResult
	if err := json.Unmarshal([]byte(out), &rest); err != nil || rest.Verified != 10 || !rest.Complete || first.Failed+rest.Failed != 2 ||
		first.PolicyRefused+rest.PolicyRefused != 1 {
		t.Fatalf("rest: %s", out)
	}

	// The policy revision alone: it opens, so the walk exits 0, and 1 only
	// with --strict-policy.
	only := []string{"report", "verify", "--limit", "1", "--format", "json"}
	if i := slices.Index(ids, policy); i > 0 {
		only = append(only, "--after", ids[i-1])
	}
	code, out, _ = cli(t, only...)
	var alone verifyResult
	if err := json.Unmarshal([]byte(out), &alone); err != nil || code != verifyAllOpened || alone.Outcome != "all_opened" || alone.Verified != 1 || alone.PolicyRefused != 1 {
		t.Fatalf("policy revision: %d %s", code, out)
	}
	code, out, _ = cli(t, append(only, "--strict-policy")...)
	alone = verifyResult{}
	if err := json.Unmarshal([]byte(out), &alone); err != nil || code != 1 || alone.Outcome != "all_opened" || !alone.StrictPolicy || alone.PolicyRefused != 1 {
		t.Fatalf("strict policy: %d %s", code, out)
	}

	// Only the intact revisions: exit 0.
	_, out, _ = cli(t, "report", "verify", "--project", domain.NewID(), "--format", "json")
	var none verifyResult
	if err := json.Unmarshal([]byte(out), &none); err != nil || none.Verified != 0 || none.Outcome != "all_opened" {
		t.Fatalf("unknown project: %s", out)
	}
	if got := auditRows(t, pool); got != before {
		t.Fatalf("verify wrote %d audit rows", got-before)
	}
}

// TC-609: verify reads a database whose last migrations are not applied yet
// (the stored reports need only the reports table) and refuses one migrated
// by a later release or with a history this binary does not know.
func TestReportVerifySchemaStates(t *testing.T) {
	pool, _ := isolatedStore(t)
	ctx := context.Background()
	latest, err := migrations.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	// Newer: the next migration, which this binary does not have, is applied.
	if _, err := pool.Exec(ctx, "INSERT INTO "+migrations.HistoryTable+" SELECT version+1, name||'-later', checksum, applied_at FROM "+migrations.HistoryTable+" WHERE version=$1", latest); err != nil {
		t.Fatal(err)
	}
	code, out, _ := cli(t, "report", "verify", "--format", "json")
	var res verifyResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != 1 || res.Outcome != "refused" || res.RefusedBecause != "schema_newer" ||
		res.Schema.State != "newer" || res.Verified != 0 {
		t.Fatalf("newer: %d %s", code, out)
	}
	code, out, _ = cli(t, "report", "verify")
	if code != verifyRefused || !strings.Contains(out, "refused           schema_newer") {
		t.Fatalf("newer text: %d %q", code, out)
	}
	// Outdated: the history ends before this binary's last migration (the
	// schema itself is the current one; an older schema was not built here).
	if _, err := pool.Exec(ctx, "DELETE FROM "+migrations.HistoryTable+" WHERE version>=$1", latest); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := cli(t, "report", "verify", "--format", "json")
	res = verifyResult{}
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != verifyAllOpened || res.Schema.State != "outdated" || res.Schema.Applied != latest-1 || res.Outcome != "all_opened" {
		t.Fatalf("outdated: %d %s %s", code, out, stderr)
	}
	code, out, _ = cli(t, "report", "verify")
	if code != verifyAllOpened || !strings.Contains(out, "migrations are not applied yet") {
		t.Fatalf("outdated text: %d %q", code, out)
	}
	// Inconsistent: a recorded migration whose checksum differs from this
	// binary's.
	if _, err := pool.Exec(ctx, "UPDATE "+migrations.HistoryTable+" SET checksum=$1 WHERE version=1", strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	code, out, _ = cli(t, "report", "verify", "--format", "json")
	res = verifyResult{}
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != verifyRefused || res.RefusedBecause != "schema_inconsistent" {
		t.Fatalf("inconsistent: %d %s", code, out)
	}
}

// TC-608: bytes that no longer match their recorded digest are reported as
// such (the table's CHECK keeps them from being stored, so this is checked on
// the record), before decoding.
func TestOpenStoredReasons(t *testing.T) {
	body := pinnedBody(t, "29", "report.json")
	rec := postgres.ReportRecord{ID: domain.NewID(), RunID: domain.NewID(), Revision: 1, Body: body, BodySHA256: domain.Digest(body)}
	if reason, _, _ := checkRevision(rec); reason != "" {
		t.Fatalf("intact revision: %s", reason)
	}
	rec.BodySHA256 = domain.Digest([]byte("other"))
	if reason, _, _ := checkRevision(rec); reason != reasonDigestMismatch {
		t.Fatalf("changed bytes: %s", reason)
	}
}

// TC-614: a revision whose check does not finish within --revision-timeout
// fails with render_timeout, and the walk stops there instead of hanging:
// exit 1, complete false, stopped_at and last_report_id name it, and
// resuming after it reads the rest. The stuck revision is the first in ID
// order, so no other revision's check (slow under -race) meets the bound.
func TestReportVerifyStopsAtARevisionThatDoesNotRender(t *testing.T) {
	pool, _ := isolatedStore(t)
	_, reports, corrupt, foreign, policy := seedStoredReports(t, pool)
	ids := []string{corrupt, foreign, policy}
	for _, r := range reports {
		ids = append(ids, r.id)
	}
	slices.Sort(ids)
	stuck := ids[0]
	release, finished := make(chan struct{}), make(chan struct{})
	check := checkRevision
	checkRevision = func(rec postgres.ReportRecord) (string, string, []string) {
		if rec.ID == stuck {
			defer close(finished)
			<-release
		}
		return check(rec)
	}
	t.Cleanup(func() { checkRevision = check })

	start := time.Now()
	code, out, stderr := cli(t, "report", "verify", "--format", "json", "--revision-timeout", "300ms")
	elapsed := time.Since(start)
	close(release)
	select {
	case <-finished:
	case <-time.After(time.Minute):
		t.Fatal("the stuck revision was never checked")
	}
	var res verifyResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	checkVerifySchema(t, []byte(out))
	if code != verifyFailures || res.Outcome != "failures" || res.Verified != 1 || res.Complete || res.StoppedAt == nil || *res.StoppedAt != stuck ||
		res.LastReportID == nil || *res.LastReportID != stuck || !strings.Contains(stderr, "--after "+stuck) || elapsed > time.Minute {
		t.Fatalf("exit %d after %s: %s %s", code, elapsed, out, stderr)
	}
	timedOut := 0
	for _, b := range res.Builders {
		for _, f := range b.Failures {
			if f.Reason == reasonRenderTimeout {
				if f.ReportID != stuck || f.Format != "" || b.Reasons[reasonRenderTimeout] != 1 {
					t.Errorf("failure %+v of builder %+v", f, b)
				}
				timedOut++
			}
		}
	}
	if timedOut != 1 {
		t.Fatalf("render_timeout failures: %d", timedOut)
	}
	var text strings.Builder
	printVerify(&text, res)
	if !strings.Contains(text.String(), "stopped report "+stuck) || !strings.Contains(text.String(), "continue with --after "+stuck) ||
		!strings.Contains(text.String(), reasonRenderTimeout+" 1") {
		t.Fatalf("text: %q", text.String())
	}

	checkRevision = check
	_, out, _ = cli(t, "report", "verify", "--after", stuck, "--format", "json")
	var rest verifyResult
	if err := json.Unmarshal([]byte(out), &rest); err != nil || rest.Verified != len(ids)-1 || !rest.Complete || rest.StoppedAt != nil {
		t.Fatalf("rest: %s", out)
	}
}

// TC-610: usage errors exit 2 before any database is opened.
func TestReportVerifyArguments(t *testing.T) {
	t.Setenv("CODEYE_DATABASE_URL", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, args := range [][]string{
		{"report"}, {"report", "export"}, {"report", "verify", "--format", "xml"}, {"report", "verify", "--project", "x"},
		{"report", "verify", "--after", "x"}, {"report", "verify", "--limit", "-1"}, {"report", "verify", "--failures", "1001"},
		{"report", "verify", "--timeout", "0s"}, {"report", "verify", "--revision-timeout", "0s"}, {"report", "verify", "extra"},
	} {
		if code, out, stderr := cli(t, args...); code != verifyUsage || out != "" || stderr == "" {
			t.Errorf("%v: code %d out %q err %q", args, code, out, stderr)
		}
	}
}

// storeMigratedThrough is isolatedStore with only migrations 1 to n applied,
// as a release that shipped migration n left the database: each file of
// migrations/sql runs as it is and is recorded in the history table with its
// checksum, and nothing later exists.
func storeMigratedThrough(t *testing.T, n int) *pgxpool.Pool {
	t.Helper()
	pool, _ := isolatedStoreWith(t, func(ctx context.Context, conn *pgx.Conn) error {
		ms, err := migrations.Embedded()
		if err != nil {
			return err
		}
		if _, err := conn.Exec(ctx, `CREATE TABLE `+migrations.HistoryTable+` (
			version    integer     PRIMARY KEY CHECK (version >= 1),
			name       text        NOT NULL,
			checksum   text        NOT NULL CHECK (checksum ~ '^[0-9a-f]{64}$'),
			applied_at timestamptz NOT NULL DEFAULT clock_timestamp())`); err != nil {
			return err
		}
		for _, m := range ms[:n] {
			sql, err := os.ReadFile(fmt.Sprintf("../../migrations/sql/%04d_%s.sql", m.Version, m.Name))
			if err != nil {
				return err
			}
			if _, err := conn.PgConn().Exec(ctx, string(sql)).ReadAll(); err != nil {
				return fmt.Errorf("%04d: %w", m.Version, err)
			}
			if _, err := conn.Exec(ctx, "INSERT INTO "+migrations.HistoryTable+" (version, name, checksum) VALUES ($1, $2, $3)", m.Version, m.Name, m.Checksum); err != nil {
				return err
			}
		}
		return nil
	})
	return pool
}

// storeOldRevision inserts one stored revision with the reports columns every
// schema since migration 5 has. The rows it refers to (project, run, attempt)
// are not built at that schema: the foreign keys of the test's own reports
// table are dropped instead; the digest check and immutability stay.
func storeOldRevision(t *testing.T, pool *pgxpool.Pool, builder string, body []byte) string {
	t.Helper()
	ctx := context.Background()
	rows, err := pool.Query(ctx, "SELECT conname FROM pg_constraint WHERE conrelid = 'reports'::regclass AND contype = 'f'")
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(names) == 0 {
		t.Fatalf("foreign keys of reports: %v %v", names, err)
	}
	for _, name := range names {
		if _, err := pool.Exec(ctx, "ALTER TABLE reports DROP CONSTRAINT "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	id := domain.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO reports(id,project_id,run_id,revision,attempt_id,lease_epoch,input_digest,schema_version,builder_version,status,quality_verdict,body,body_sha256)
		VALUES($1,$2,$3,1,$4,1,$5,'0.1',$6,'partial','inconclusive',$7,$8)`,
		id, domain.NewID(), domain.NewID(), domain.NewID(), domain.Digest([]byte(id)), builder, body, domain.Digest(body)); err != nil {
		t.Fatal(err)
	}
	return id
}

// TC-611: verify with this binary reads a database whose schema an earlier
// release left: migrations applied only up to 5 (the reports table) holding a
// builder-28 revision, and up to 16 (the migrations of release v0.1.3, whose
// builder was 19) holding that release's builder-19 revision. The schema is
// outdated, nothing is migrated, and the revision opens. Below 5 there is no
// reports table, which is a refusal (exit 1).
func TestReportVerifyOnAnEarlierSchema(t *testing.T) {
	latest, err := migrations.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		through int
		builder string
	}{{postgres.StoredReportsSince, "28"}, {16, "19"}} {
		pool := storeMigratedThrough(t, c.through)
		id := storeOldRevision(t, pool, c.builder, pinnedBody(t, c.builder, "report.json"))
		code, out, stderr := cli(t, "report", "verify", "--format", "json")
		var res verifyResult
		if err := json.Unmarshal([]byte(out), &res); err != nil || code != verifyAllOpened || res.Outcome != "all_opened" ||
			res.Schema != (verifySchema{Applied: c.through, Latest: latest, State: "outdated"}) || res.Verified != 1 || res.Opened != 1 ||
			res.LastReportID == nil || *res.LastReportID != id || len(res.Builders) != 1 || res.Builders[0].BuilderVersion != c.builder {
			t.Fatalf("schema through %d: %d %s %s", c.through, code, out, stderr)
		}
		var applied int
		if err := pool.QueryRow(context.Background(), "SELECT max(version) FROM "+migrations.HistoryTable).Scan(&applied); err != nil || applied != c.through {
			t.Fatalf("verify migrated the database to %d (%v)", applied, err)
		}
	}
	storeMigratedThrough(t, postgres.StoredReportsSince-1)
	code, out, _ := cli(t, "report", "verify", "--format", "json")
	var res verifyResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != 1 || res.Outcome != "refused" || res.RefusedBecause != "schema_without_reports" {
		t.Fatalf("schema without reports: %d %s", code, out)
	}
}
