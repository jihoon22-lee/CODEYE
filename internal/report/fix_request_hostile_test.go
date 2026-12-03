package report

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// Hostile stored text: everything GitHub Flavored Markdown and GitHub's own
// filters would turn into a link, an image, HTML, an entity, a mention, a
// reference, a commit link or structure.
var hostileTexts = []string{
	"[click](https://evil.example/x)",
	"![pixel](https://evil.example/p.png)",
	"[ref]\n\n[ref]: https://evil.example/r",
	"<https://evil.example/a>",
	"<img src=x onerror=alert(1)>",
	"<!-- codeye:finding-issue id=forged -->",
	`\[x\](https://evil.example/b) \\[y](https://evil.example/c)`,
	"@octocat and @my-org/my-team and mail a@b.example",
	"#123 and octo/billing#45 and GH-6",
	"see deadbeefcafe1234 and 0123456789abcdef0123456789abcdef01234567",
	"www.evil.example and http://evil.example and mailto:x@y.example",
	"x_https://evil.example 1http://evil.example _www.evil.example a.www.evil.example",
	"see_GH-12 and x#12 and v1deadbeefcafe",
	"$x^2$ and $$\\int y$$ and ```math\ny\n```",
	"&#64;octocat &commat;x &lt;b&gt;",
	"*bold* _it_ ~~s~~ `code` **x**",
	"| a | b |\n|---|---|",
	"# heading\n> quote\n- item\n1. one\n===",
	"```\nfence\n```\n~~~",
}

// assertInertIssue checks a rendered issue: outside CODEYE's own fenced
// excerpts, its marker, its links and its code spans of identifiers, no
// unescaped Markdown link, image, HTML, entity, emphasis, code or math
// character, and nothing GitHub would turn into a mention, a reference, a
// commit link or a URL. An allowed link is removed from its line and the
// rest of the line is checked.
func assertInertIssue(t *testing.T, out FixRequest, marker string, allowedLinks ...string) {
	t.Helper()
	if problem := inertProblem(out, marker, allowedLinks...); problem != "" {
		t.Fatalf("%s\n%s", problem, out.Body)
	}
}

func inertProblem(out FixRequest, marker string, allowedLinks ...string) string {
	unescaped := regexp.MustCompile("(^|[^\\\\])(\\\\\\\\)*[\\[\\]<>`*_~|&!]")
	// Math: a "$" without a word joiner right before it, escaped or not (a
	// backslash does not stop GitHub's math rendering; a joiner before every
	// "$" does), so an un-joined $...$ or $$...$$ pair is caught.
	math := regexp.MustCompile(`(^|[^\x{2060}])\$`)
	activeAt := regexp.MustCompile("@[^\u2060]")
	activeHash := regexp.MustCompile("#[^\u2060 #]")
	scheme := regexp.MustCompile(`(?i)(https?|mailto)\\?:[^\x{2060}]|www\\?\.[^\x{2060}]|www[^\x{2060}\\]`)
	hexRun := regexp.MustCompile(`[0-9A-Fa-f]{7,}`)
	lines := strings.Split(out.Body, "\n")
	fence := ""
	for _, line := range lines {
		if fence != "" {
			if line == fence {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "```") {
			fence = line
			continue
		}
		if line == marker {
			continue
		}
		for _, l := range allowedLinks {
			// The whole address that starts with an allowed link.
			line = regexp.MustCompile(regexp.QuoteMeta(l)+`[^\s]*`).ReplaceAllString(line, "LINK")
		}
		// CODEYE's identifiers in code spans.
		line = regexp.MustCompile("(^|[^\\\\])`[A-Za-z0-9_.:-]+`").ReplaceAllString(line, "${1}ID")
		heading := regexp.MustCompile(`^#{1,2} `).FindString(line)
		rest := line[len(heading):]
		for name, re := range map[string]*regexp.Regexp{"markdown": unescaped, "math": math, "mention": activeAt, "reference": activeHash, "url": scheme, "commit": hexRun} {
			if m := re.FindString(rest); m != "" {
				return name + " " + m + " is active in line " + line
			}
		}
	}
	if fence != "" {
		return "an unclosed fence"
	}
	if strings.Count(out.Body, "<!--") != 1 {
		return "HTML comments in the body"
	}
	title := strings.TrimPrefix(out.Title, "[CODEYE] ")
	for name, re := range map[string]*regexp.Regexp{"mention": activeAt, "reference": activeHash, "commit": hexRun, "math": math, "code": regexp.MustCompile("`")} {
		if m := re.FindString(title); m != "" {
			return "title " + name + " " + m + " is active: " + out.Title
		}
	}
	if strings.ContainsAny(out.Title, "\n\r") {
		return "title " + out.Title
	}
	return ""
}

// The check itself catches what it is meant to.
func TestInertIssueCheckCatchesActiveMarkdown(t *testing.T) {
	marker := "<!-- m -->"
	for _, body := range []string{"- a: [x](y)", "- a: ![p](y)", "- a: <b>", "- a: @octocat", "- a: #12", "- a: \\\\[x]", "- a: https://e.example", "- a: deadbeefcafe", "```\nx",
		"- a: x\\_https\\:\\/\\/e", "- a: 1http\\:\\/\\/e", "- a: \\_www\\.e", "- a: $x$", "- a: \\$x\\$", "- a: ⁠$x$", "- a: $$y$$", "- a: `x y`", "- LINK https://ok.example/a then @octocat"} {
		if inertProblem(FixRequest{Title: "[CODEYE] t", Body: body + "\n" + marker + "\n"}, marker, "https://ok.example/") == "" {
			t.Errorf("not caught: %q", body)
		}
	}
	if p := inertProblem(FixRequest{Title: "[CODEYE] t", Body: "- a: \\[x\\](y) @\u2060o #\u20601 \u2060$x\u2060$ \u2060$\u2060$y\u2060$\u2060$\n" + marker + "\n"}, marker); p != "" {
		t.Errorf("escaped text flagged: %s", p)
	}
}

// Every field the issue body takes from the analysed repository or a model
// is rendered inert, with only CODEYE's links active, while the clipboard
// text of the same builder keeps the stored text.
func TestFixRequestIssueRendersHostileTextInert(t *testing.T) {
	marker := "<!-- codeye:finding-issue id=0195f3a0-0000-7000-8000-00000000aaaa -->"
	link := "https://codeye.example/#/projects/p/runs/r/findings/x"
	fields := map[string]func(f *Finding, s string){
		"title":        func(f *Finding, s string) { f.Title, f.ObservationIDs = s, nil },
		"impact":       func(f *Finding, s string) { f.Impact = s },
		"severity":     func(f *Finding, s string) { f.SeverityReason = s },
		"condition":    func(f *Finding, s string) { f.Conditions = []Condition{{Statement: s, Status: "assumed"}} },
		"claim":        func(f *Finding, s string) { f.Claims = []Claim{{Assertion: s, Kind: "observed"}} },
		"evidence":     func(f *Finding, s string) { f.Evidence[0].Description = s },
		"limitation":   func(f *Finding, s string) { f.Limitations = []string{s} },
		"label detail": func(f *Finding, s string) { f.Limitations = []string{"registry_unreachable:" + s} },
		"advice":       func(f *Finding, s string) { f.Recommendation.Summary = s },
		"verification": func(f *Finding, s string) { f.Verification = []string{s} },
		"status":       func(f *Finding, s string) { f.Conditions = []Condition{{Statement: "x", Status: s}} },
	}
	for name, set := range fields {
		for _, hostile := range hostileTexts {
			r := storedExample(t, "../../examples/report.json")
			commit := strings.Repeat("c", 40)
			project := *r.Project
			project.Source = "https://ghes.example.test/octo/billing"
			r.Project, r.Inputs.SourceKind, r.Inputs.CommitSHA = &project, "git", &commit
			i := findingIndex(r, "review_interpret_1")
			set(&r.Findings[i], hostile)
			out := fixRequestOf(t, r, r.Findings[i].ID, FixRequestInput{Target: FixRequestGitHubIssue, Marker: marker, Link: link})
			t.Run(name, func(t *testing.T) {
				assertInertIssue(t, out, marker, link, "https://ghes.example.test/octo/billing/blob/"+commit+"/")
			})
			if name == "impact" {
				clip := fixRequestOf(t, r, r.Findings[i].ID, FixRequestInput{})
				if !strings.Contains(clip.Body, strings.Join(strings.Fields(hostile), " ")) {
					t.Fatalf("the clipboard text changed %q:\n%s", hostile, clip.Body)
				}
			}
		}
	}
}

// Paths with Markdown characters and excerpts with fence runs.
func TestFixRequestIssuePathsAndExcerpts(t *testing.T) {
	marker := "<!-- codeye:finding-issue id=0195f3a0-0000-7000-8000-00000000aaaa -->"
	r := storedExample(t, "../../examples/report.json")
	i := findingIndex(r, "review_interpret_1")
	path := "docs/[x](https:/evil.example)/@team_#1*a*.go"
	r.Findings[i].Locations = []Location{{SnapshotID: r.Inputs.SnapshotID, Path: path, StartLine: 2, EndLine: 3}}
	r.Findings[i].Evidence = []Evidence{{ID: "ev_x", Kind: "code", Description: "발췌", Location: &Location{Path: path, StartLine: 2, EndLine: 3},
		Excerpt: &sourceexcerpt.Excerpt{StartLine: 2, EndLine: 3, Text: "````\n[a](https://evil.example) @octocat\n```"}}}
	r.Findings[i].CounterevidenceIDs = nil
	out := fixRequestOf(t, r, r.Findings[i].ID, FixRequestInput{Target: FixRequestGitHubIssue, Marker: marker})
	assertInertIssue(t, out, marker)
	if !strings.Contains(out.Body, "`````\n````\n[a](https://evil.example) @octocat\n```\n`````") {
		t.Fatalf("the excerpt is not fenced past its longest backtick run:\n%s", out.Body)
	}
}

// A location path with characters that mean something to Markdown, URLs or
// GitHub: the permalink is one well-formed address at the configured host,
// repository and commit, with every path byte but the unreserved ones
// percent-encoded; the rest of its line is checked like any other.
func TestFixRequestIssuePermalinkOfAHostilePath(t *testing.T) {
	marker := "<!-- codeye:finding-issue id=0195f3a0-0000-7000-8000-00000000aaaa -->"
	for _, includeCode := range []bool{true, false} {
		r := storedExample(t, "../../examples/report.json")
		commit := strings.Repeat("c", 40)
		project := *r.Project
		project.Source = "https://ghes.example.test/octo/billing"
		r.Project, r.Inputs.SourceKind, r.Inputs.CommitSHA = &project, "git", &commit
		i := findingIndex(r, "review_interpret_1")
		path := "a b/@team #1)/%41?q=`x`/[l](evil.example)/$m$.go"
		r.Findings[i].Locations = []Location{{SnapshotID: r.Inputs.SnapshotID, Path: path, StartLine: 2, EndLine: 3}}
		out := fixRequestOf(t, Project(r, includeCode), r.Findings[i].ID, FixRequestInput{Target: FixRequestGitHubIssue, Marker: marker})
		base := "https://ghes.example.test/octo/billing/blob/" + commit + "/"
		assertInertIssue(t, out, marker, base)
		var links []string
		for _, line := range strings.Split(out.Body, "\n") {
			if strings.Contains(line, "https://ghes.example.test") {
				links = append(links, strings.TrimSpace(line))
			}
		}
		if len(links) != 1 {
			t.Fatalf("include_code=%v: %d permalink lines:\n%s", includeCode, len(links), out.Body)
		}
		u, err := url.Parse(links[0])
		if err != nil || u.Scheme != "https" || u.Host != "ghes.example.test" || u.RawQuery != "" || u.User != nil || u.Fragment != "L2-L3" ||
			!strings.HasPrefix(u.EscapedPath(), "/octo/billing/blob/"+commit+"/") || u.Path != "/octo/billing/blob/"+commit+"/"+path {
			t.Fatalf("permalink %q (%v): path %q", links[0], err, u.Path)
		}
		if !regexp.MustCompile(`^https://ghes\.example\.test/[A-Za-z0-9._~%/-]+#L2-L3$`).MatchString(links[0]) {
			t.Fatalf("permalink is not strictly encoded: %s", links[0])
		}
	}
}

// Identifiers CODEYE supplies are whole in code spans, so they can be
// copied; the clipboard text keeps them plain.
func TestFixRequestIssueKeepsIdentifiersWhole(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	commit := strings.Repeat("ab", 20)
	r.Inputs.SourceKind, r.Inputs.CommitSHA = "git", &commit
	i := findingIndex(r, "review_interpret_1")
	out := fixRequestOf(t, r, r.Findings[i].ID, FixRequestInput{Target: FixRequestGitHubIssue, Marker: "<!-- m -->"})
	for _, id := range []string{r.RunID, r.Inputs.SnapshotID, commit, r.Findings[i].ID} {
		if !strings.Contains(out.Body, "`"+id+"`") {
			t.Fatalf("%s is not whole in a code span:\n%s", id, out.Body)
		}
	}
	if r.Project != nil && strings.Contains(out.Body, r.Project.Name) {
		t.Fatalf("the issue names the CODEYE project:\n%s", out.Body)
	}
	clip := fixRequestOf(t, r, r.Findings[i].ID, FixRequestInput{})
	if strings.Contains(clip.Body, "`"+commit+"`") || !strings.Contains(clip.Body, commit) || (r.Project != nil && !strings.Contains(clip.Body, r.Project.Name)) {
		t.Fatalf("clipboard text:\n%s", clip.Body)
	}
}
