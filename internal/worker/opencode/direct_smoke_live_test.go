package opencode_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/reviewanswer"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// dirSource serves the files of a directory (no hidden directories, text
// files up to 1 MiB) as a direct review session's snapshot. It is the smoke's
// stand-in for the review's screened snapshot; it applies no secrets screen,
// so it is only for a source the operator chose.
type dirSource struct {
	root   string
	digest string
	files  []explore.File
	known  map[string]bool
}

func newDirSource(t *testing.T, root string) *dirSource {
	t.Helper()
	d := &dirSource{root: root, digest: strings.Repeat("0", 64), known: map[string]bool{}}
	err := filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if e.IsDir() {
			if rel != "." && (strings.HasPrefix(e.Name(), ".") || e.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return nil
		}
		rel = filepath.ToSlash(rel)
		d.files = append(d.files, explore.File{Path: rel, Size: info.Size()})
		d.known[rel] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(d.files, func(i, j int) bool { return d.files[i].Path < d.files[j].Path })
	return d
}

func (d *dirSource) Files() []explore.File { return d.files }

func (d *dirSource) Lines(p string) ([]string, string, error) {
	if !d.known[p] {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	b, err := os.ReadFile(filepath.Join(d.root, filepath.FromSlash(p)))
	if err != nil {
		return nil, "", err
	}
	if !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return nil, explore.RefuseUnreadable, nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n"), "", nil
}

func (d *dirSource) EvidenceID(p string, start, end int) string {
	b, _ := os.ReadFile(filepath.Join(d.root, filepath.FromSlash(p)))
	sum := sha256.Sum256(b)
	return record.ExcerptID(d.digest, p, hex.EncodeToString(sum[:]), start, end)
}

// areas are the source's top directories that hold the most files, at
// most four, as a session's starting areas.
func (d *dirSource) areas() []string {
	count := map[string]int{}
	for _, f := range d.files {
		if top, _, ok := strings.Cut(f.Path, "/"); ok {
			count[top]++
		}
	}
	var names []string
	for k := range count {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		return count[names[i]] > count[names[j]] || count[names[i]] == count[names[j]] && names[i] < names[j]
	})
	if len(names) > 4 {
		names = names[:4]
	}
	return names
}

var closedPortURL = regexp.MustCompile(`"(baseURL|baseUrl|base_url)"\s*:\s*"[^"]*"`)

// TestLiveDirectReviewSmoke runs one direct review session against a real
// model through the session calls, the session profile and the pack's
// direct review texts, and logs counts only (never the model's text, the
// source's paths or the model's address). Explicit opt-in:
// CODEYE_TEST_OPENCODE_BIN, CODEYE_SMOKE_SOURCE (a directory),
// CODEYE_SMOKE_CONFIG_FILE and CODEYE_SMOKE_MODEL (an OpenCode
// configuration file and its model), CODEYE_SMOKE_SCRATCH (an absolute
// directory), CODEYE_SMOKE_CASE: "plain" (one session, CODEYE_SMOKE_MINUTES,
// default 12), "cut" (a 75 s first message, then the timeout follow-up),
// "cutnowrap" (the cut without the wrap-up note) or
// "provider" (the first message against a closed port, then a new session).
func TestLiveDirectReviewSmoke(t *testing.T) {
	bin, src, conf, model, scratch, kind := os.Getenv("CODEYE_TEST_OPENCODE_BIN"), os.Getenv("CODEYE_SMOKE_SOURCE"), os.Getenv("CODEYE_SMOKE_CONFIG_FILE"),
		os.Getenv("CODEYE_SMOKE_MODEL"), os.Getenv("CODEYE_SMOKE_SCRATCH"), os.Getenv("CODEYE_SMOKE_CASE")
	if bin == "" || src == "" || conf == "" || model == "" || scratch == "" || kind == "" {
		t.Skip("direct review smoke not requested")
	}
	home, _ := os.UserHomeDir()
	if kind == "provider" {
		raw, err := os.ReadFile(conf)
		if err != nil {
			t.Fatal(err)
		}
		broken := closedPortURL.ReplaceAll(raw, []byte(`"$1": "http://127.0.0.1:9/v1"`))
		conf = filepath.Join(scratch, "closed-port.json")
		if err := os.WriteFile(conf, broken, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	digest, _ := opencode.PinNativeConfig(conf, model, home)
	cfg := opencode.Config{Executable: bin, Model: model, ConfigFile: conf, NativeHome: home, NativeConfigDigest: digest, Timeout: 10 * time.Minute}
	source := newDirSource(t, src)
	text, err := reviewpack.ReviewPathText(reviewpack.ListDirect, reviewpack.TextReview)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := reviewpack.Fill(text, map[string]string{reviewpack.PlaceAreas: reviewpack.RenderAreas(source.areas())})
	if err != nil {
		t.Fatal(err)
	}
	wrap, _ := reviewpack.ReviewPathText(reviewpack.ListDirect, reviewpack.TextWrapUp)
	follow, _ := reviewpack.ReviewPathText(reviewpack.ListDirect, reviewpack.TextTimeoutFollowup)
	if kind == "cutnowrap" {
		// The cut without the wrap-up note: the limit, not the note, ends
		// the first message.
		kind, wrap = "cut", ""
	}
	minutes := 12
	if kind == "cut" {
		minutes = 0
	}
	if v := os.Getenv("CODEYE_SMOKE_MINUTES"); v != "" && kind == "plain" {
		json.Unmarshal([]byte(v), &minutes)
	}
	limit := time.Duration(minutes) * time.Minute
	if kind == "cut" {
		limit = 75 * time.Second
	}
	run := func(label string, cfg opencode.Config) (opencode.Reply, *explore.Session) {
		dir, err := os.MkdirTemp(scratch, "findings-")
		if err != nil {
			t.Fatal(err)
		}
		state, err := explore.NewSession(explore.Profile{Timeout: limit, WrapUpNote: wrap, Dir: dir, OfferSubmit: true, SearchFiles: len(source.files) + 1})
		if err != nil {
			t.Fatal(err)
		}
		s, err := cfg.OpenSession(&executor.Executor{}, scratch, source.digest, "session", nil)
		if err != nil {
			t.Fatal(err)
		}
		started := time.Now()
		r := s.Send(t.Context(), opencode.Message{Text: msg, Explore: source, Tools: state, Timeout: limit})
		t.Logf("%s first message: reason %q, cleanup %s, %s, session named %v, tokens %+v, answer %d bytes, numbered items %d",
			label, r.Reason, r.Cleanup, time.Since(started).Round(time.Second), r.SessionID != "", r.Usage, len(r.Text), len(reviewanswer.SplitItems(r.Text).Items))
		before := len(state.Findings())
		if r.Reason == "model_timeout" {
			started = time.Now()
			f := s.Send(t.Context(), opencode.Message{Text: follow, Explore: source, Tools: state, Timeout: 10 * time.Minute})
			t.Logf("%s follow-up: reason %q, %s, findings before %d after %d, answer %d bytes, numbered items %d",
				label, f.Reason, time.Since(started).Round(time.Second), before, len(state.Findings()), len(f.Text), len(reviewanswer.SplitItems(f.Text).Items))
		}
		if c := s.Close(); c != executor.CleanupConfirmed {
			t.Errorf("%s: close %s", label, c)
		}
		state.Close()
		return r, state
	}
	report := func(label string, state *explore.Session) {
		sum := state.Summary()
		c := sum.Counts
		t.Logf("%s tools: %d calls (%d reads, %d searches, %d lists, %d submissions, %d unknown), %d refused, %d bytes served, %d files read, wrap-up from call %d, budget spent %v",
			label, c.Calls, c.Reads, c.Searches, c.Lists, c.Submissions, c.Unknown, c.Refused, c.Bytes, len(sum.Served), sum.WrapUpCall, sum.Exhausted)
		var log struct {
			Calls []explore.SessionCall `json:"calls"`
		}
		if raw, err := state.Artifact(); err == nil {
			json.Unmarshal(raw, &log)
		}
		refusals := map[string]int{}
		afterWrap, beforeWrap := 0, 0
		for _, e := range log.Calls {
			if e.Tool == explore.ToolSubmit {
				if e.Refusal != "" {
					refusals[e.Refusal]++
				} else if e.WrapUp {
					afterWrap++
				} else {
					beforeWrap++
				}
			}
		}
		findings := state.Findings()
		locs, sev := 0, map[string]int{}
		for _, f := range findings {
			locs += len(f.Locations)
			sev[f.Severity]++
		}
		t.Logf("%s findings: %d accepted (%d locations, severities %v), submissions refused %v, accepted before the wrap-up %d, with it %d",
			label, len(findings), locs, sev, refusals, beforeWrap, afterWrap)
	}
	switch kind {
	case "plain", "cut":
		_, state := run(kind, cfg)
		report(kind, state)
	case "provider":
		r, state := run("closed port", cfg)
		report("closed port", state)
		t.Logf("closed port: provider %+v, held earlier %v", r.Provider, r.ProviderEarlier)
		holds, _ := filepath.Glob(filepath.Join(scratch, "opencode.provider-failure-*.json"))
		t.Logf("closed port: provider hold files %d", len(holds))
		r2, state2 := run("closed port, new session", cfg)
		report("closed port, new session", state2)
		t.Logf("closed port, new session: provider %+v, held earlier %v", r2.Provider, r2.ProviderEarlier)
	default:
		t.Fatalf("unknown case %q", kind)
	}
}
