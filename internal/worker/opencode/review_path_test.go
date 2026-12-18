package opencode

import (
	"os"
	"path/filepath"
	"testing"
)

// TC-1545: the review path choice. excerpt and direct are taken as
// configured; auto takes the direct path only on OpenCode 2.x with a
// configuration whose tool calls were verified, and says why otherwise.
func TestDirectReviewChoice(t *testing.T) {
	dir := t.TempDir()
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
		{"default", Config{}, "2.4.5", ReviewPathExcerpt, PathConfigured},
		{"excerpt", Config{ReviewPath: ReviewPathExcerpt}, "2.4.5", ReviewPathExcerpt, PathConfigured},
		{"direct on 1.x", Config{ReviewPath: ReviewPathDirect}, "1.19.5", ReviewPathDirect, PathConfigured},
		{"auto, key file, 2.x", with(key, ReviewPathAuto), "2.4.5", ReviewPathDirect, PathToolsVerified},
		{"auto, key file, 1.x", with(key, ReviewPathAuto), "1.19.5", ReviewPathExcerpt, PathOpenCodeUnsupported},
		{"auto, version unknown", with(key, ReviewPathAuto), "", ReviewPathExcerpt, PathOpenCodeUnknown},
		{"auto, OpenAI-compatible key file", with(compatible, ReviewPathAuto), "2.4.5", ReviewPathExcerpt, PathToolsNotVerified},
		{"auto, unreadable key file", with(Config{Model: "openai/gpt-x", CredentialFile: filepath.Join(dir, "none.json")}, ReviewPathAuto), "2.4.5", ReviewPathExcerpt, PathToolsNotVerified},
		{"auto, no model", Config{ReviewPath: ReviewPathAuto}, "2.4.5", ReviewPathExcerpt, PathToolsNotVerified},
		{"auto, other provider", with(Config{Model: "zai/glm", CredentialFile: "/k"}, ReviewPathAuto), "2.4.5", ReviewPathExcerpt, PathToolsNotVerified},
		{"auto, verified package", with(Config{Model: "local/m", ConfigFile: native("@ai-sdk/openai-compatible")}, ReviewPathAuto), "2.6.3", ReviewPathDirect, PathToolsVerified},
		{"auto, other package", with(Config{Model: "local/m", ConfigFile: native("@ai-sdk/other")}, ReviewPathAuto), "2.4.5", ReviewPathExcerpt, PathToolsNotVerified},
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
	if NormalReviewPath(ReviewPathExcerpt) != "" || NormalReviewPath(ReviewPathAuto) != ReviewPathAuto {
		t.Fatal("NormalReviewPath")
	}
}

func with(c Config, path string) Config {
	c.ReviewPath = path
	return c
}
