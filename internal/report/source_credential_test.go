package report

import (
	"strings"
	"testing"
)

// TC-1014: a Git snapshot's report records which credential fetched it,
// as kind and host only: inputs.source_credential, the identity row and
// the Markdown technical row. A local snapshot records none, the input
// digest changes with it, and a stored report carrying it under an older
// builder, on a local source or with an unknown kind does not open.
func TestReportRecordsTheSourceCredential(t *testing.T) {
	f := newFixture(t, goVet(t))
	sha := strings.Repeat("c", 40)
	f.in.Snapshot.Consistency, f.in.Snapshot.SourceSHA = "git_commit", &sha
	plain := build(t, f.in, DefaultRegistry())
	if plain.Inputs.SourceCredential != nil {
		t.Fatalf("credential without one recorded %+v", plain.Inputs.SourceCredential)
	}
	f.in.SourceCredential = &SourceCredential{Kind: "personal", Host: "github.com"}
	r := build(t, f.in, DefaultRegistry())
	if c := r.Inputs.SourceCredential; c == nil || *c != (SourceCredential{Kind: "personal", Host: "github.com"}) || r.Builder.Version != BuilderVersion {
		t.Fatalf("credential %+v", c)
	}
	if r.Builder.InputDigest == plain.Builder.InputDigest {
		t.Fatal("the credential is not part of the input digest")
	}
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	md := string(RenderMarkdown(r, strings.Repeat("0", 64), Korean))
	if !strings.Contains(md, `| 소스 인증 | 소유자 개인 토큰 · github\.com |`) || !strings.Contains(md, "`personal` `github.com`") {
		t.Fatalf("markdown lacks the credential:\n%s", md)
	}
	html, err := RenderHTML(r, strings.Repeat("0", 64), Korean)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), "소유자 개인 토큰 · github.com") {
		t.Fatal("HTML lacks the credential")
	}
	for kind, label := range map[string]string{"platform": "플랫폼 토큰", "none": "인증 없음", "unknown": "분석 노드의 인증정보(서비스가 모름)"} {
		f.in.SourceCredential = &SourceCredential{Kind: kind, Host: "ghe.example.test"}
		label = strings.NewReplacer("(", `\(`, ")", `\)`).Replace(label)
		if md := string(RenderMarkdown(build(t, f.in, DefaultRegistry()), strings.Repeat("0", 64), Korean)); !strings.Contains(md, label+` · ghe\.example\.test`) {
			t.Fatalf("%s not shown", kind)
		}
	}

	// A local snapshot records no credential.
	f.in.Snapshot.Consistency, f.in.Snapshot.SourceSHA = "stable_copy_best_effort", nil
	if local := build(t, f.in, DefaultRegistry()); local.Inputs.SourceCredential != nil {
		t.Fatalf("local snapshot credential %+v", local.Inputs.SourceCredential)
	}

	for name, edit := range map[string]func(*Report){
		"older builder": func(r *Report) { r.Builder.Version = "34" },
		"local source":  func(r *Report) { r.Inputs.SourceKind = "local" },
		"unknown kind":  func(r *Report) { r.Inputs.SourceCredential.Kind = "administrator" },
		"upper host":    func(r *Report) { r.Inputs.SourceCredential.Host = "GitHub.com" },
	} {
		bad := r
		c := *r.Inputs.SourceCredential
		bad.Inputs.SourceCredential = &c
		edit(&bad)
		if ValidateStored(bad) == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
