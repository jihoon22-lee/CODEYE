package opencode

import (
	"os"
	"path/filepath"
	"testing"
)

// TC-1545, TC-1577: the review path choice. excerpt and direct are taken as
// configured; auto, the default (a setting without the key), takes the
// direct path only on OpenCode 2.x with a configuration whose tool calls
// were verified and outside a pull request's run, and says why otherwise.
func TestDirectReviewChoice(t *testing.T) {
	dir := t.TempDir()
	twoPointXFile := filepath.Join(dir, "opencode.json")
	if err := os.WriteFile(twoPointXFile, []byte(twoPointX("")), 0o600); err != nil {
		t.Fatal(err)
	}
	native := func(pkg string) string {
		p := filepath.Join(dir, filepath.Base(pkg)+".json")
		body := `{"provider":{"local":{"npm":"` + pkg + `","options":{"baseURL":"http://127.0.0.1:9/v1"},"models":{"m":{}}}},"model":"local/m"}`
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	credential := func(name, extra string) string {
		p := filepath.Join(dir, name)
		body := `{"schema_version":"0.1","provider":"openai","api_key":"` + "fake-key-" + "0123456789" + `"` + extra + `}`
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	key := Config{Model: "openai/gpt-x", CredentialFile: credential("key.json", "")}
	compatible := Config{Model: "openai/gpt-x", CredentialFile: credential("compatible.json", `,"base_url":"http://127.0.0.1:9/v1","openai_compatible":true`)}
	for _, tc := range []struct {
		name    string
		cfg     Config
		version string
		path    string
		reason  string
	}{
		{"default without a model", Config{}, "2.4.5", ReviewPathExcerpt, ReasonPathToolsNotVerified},
		{"default, key file, 2.x", key, "2.4.5", ReviewPathDirect, ReasonPathToolsVerified},
		{"default, key file, 1.x", key, "1.19.5", ReviewPathExcerpt, ReasonPathOpenCodeUnsupported},
		{"default, version unknown", key, "", ReviewPathExcerpt, ReasonPathOpenCodeUnknown},
		// The common setup: a model of an OpenCode 2.x configuration file
		// whose package was verified, managed login, the kept copy's 2.4.5.
		{"default, configuration file of 2.x, 2.4.5", Config{Model: "local/Local LLM", ConfigFile: twoPointXFile}, "2.4.5", ReviewPathDirect, ReasonPathToolsVerified},
		{"default, configuration file of 2.x, untested 2.x", Config{Model: "local/Local LLM", ConfigFile: twoPointXFile}, "2.9.0", ReviewPathDirect, ReasonPathToolsVerified},
		{"excerpt", Config{ReviewPath: ReviewPathExcerpt}, "2.4.5", ReviewPathExcerpt, ReasonPathConfigured},
		{"direct on 1.x", Config{ReviewPath: ReviewPathDirect}, "1.19.5", ReviewPathDirect, ReasonPathConfigured},
		{"auto, key file, 2.x", with(key, ReviewPathAuto), "2.4.5", ReviewPathDirect, ReasonPathToolsVerified},
		{"auto, key file, 1.x", with(key, ReviewPathAuto), "1.19.5", ReviewPathExcerpt, ReasonPathOpenCodeUnsupported},
		{"auto, version unknown", with(key, ReviewPathAuto), "", ReviewPathExcerpt, ReasonPathOpenCodeUnknown},
		{"auto, OpenAI-compatible key file", with(compatible, ReviewPathAuto), "2.4.5", ReviewPathExcerpt, ReasonPathToolsNotVerified},
		{"auto, unreadable key file", with(Config{Model: "openai/gpt-x", CredentialFile: filepath.Join(dir, "none.json")}, ReviewPathAuto), "2.4.5", ReviewPathExcerpt, ReasonPathToolsNotVerified},
		{"auto, no model", Config{ReviewPath: ReviewPathAuto}, "2.4.5", ReviewPathExcerpt, ReasonPathToolsNotVerified},
		{"auto, other provider", with(Config{Model: "zai/glm", CredentialFile: "/k"}, ReviewPathAuto), "2.4.5", ReviewPathExcerpt, ReasonPathToolsNotVerified},
		{"auto, verified package", with(Config{Model: "local/m", ConfigFile: native("@ai-sdk/openai-compatible")}, ReviewPathAuto), "2.6.3", ReviewPathDirect, ReasonPathToolsVerified},
		{"auto, other package", with(Config{Model: "local/m", ConfigFile: native("@ai-sdk/other")}, ReviewPathAuto), "2.4.5", ReviewPathExcerpt, ReasonPathToolsNotVerified},
	} {
		got := DirectReviewChoice(tc.cfg, tc.version)
		if got.Path != tc.path || got.Reason != tc.reason {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
	if !ValidReviewPath("") || !ValidReviewPath(ReviewPathAuto) || ValidReviewPath("both") {
		t.Fatal("ValidReviewPath")
	}
	if err := (Config{Model: "openai/gpt-x", ReviewPath: "both"}).ValidSettings(); err == nil {
		t.Fatal("an unknown review path passed the settings check")
	}
	if NormalReviewPath(ReviewPathAuto) != "" || NormalReviewPath(ReviewPathExcerpt) != ReviewPathExcerpt || NormalReviewPath(ReviewPathDirect) != ReviewPathDirect {
		t.Fatal("NormalReviewPath")
	}
	if got := DirectReviewChoice(Config{}, "").Setting; got != ReviewPathAuto {
		t.Fatalf("a setting without the key reads as %q", got)
	}
	// A pull request's run: auto keeps the excerpt path and says why; a
	// configured path stays as it is.
	direct := DirectReviewChoice(key, "2.4.5")
	if got := direct.ForRun(true); got.Path != ReviewPathExcerpt || got.Reason != ReasonPathPullRequest || got.Setting != ReviewPathAuto || got.RecheckStatic {
		t.Fatalf("auto on a pull request: %+v", got)
	}
	if got := direct.ForRun(false); got != direct {
		t.Fatalf("auto outside a pull request: %+v", got)
	}
	for _, path := range []string{ReviewPathDirect, ReviewPathExcerpt} {
		c := DirectReviewChoice(with(key, path), "2.4.5")
		if got := c.ForRun(true); got != c {
			t.Fatalf("configured %s on a pull request: %+v", path, got)
		}
	}
}

func with(c Config, path string) Config {
	c.ReviewPath = path
	return c
}
