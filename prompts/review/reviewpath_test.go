package reviewpack

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
)

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// measuredSHA256 are the SHA-256 values the measured instruction texts were
// frozen with, before the first measured session.
var measuredSHA256 = map[string]string{
	"direct-review.md":            "d9ba2f12179d7980e9290dac8c9aaed1796426974f877c13cf7e0368f596b19c",
	"direct-review-docs.md":       "a5ffba454d755be9ce3edac24cb4fd05d98f301e39f638a7c9cae6561e45c09d",
	"direct-timeout-followup.md":  "3687b78a59b29e72e3d8e89da0030adc6967213016f295effaa28bb8132b2b62",
	"recheck-questions.md":        "84a9b8ea31942747a5e5b3aad7944f8bd4f40a57d942c2826565283d2351a2a4",
	"recheck-questions-fix.md":    "0622ad7ed4223f9d158b7bf1469a5130e59350ab2309fe2e26f235e2c7f81cad",
	"recheck-answers.md":          "821f816a73e7772014703d5a1f6906980ba5b054a0178f81894bd03010f1d4b8",
	"recheck-answers-limit.md":    "bcb8453c11cf8905defbf9eba0d1cffd0ed8902448ab6d82b3ec52ba7221d000",
	"recheck-compare.md":          "ae1c67906fe6e8725f6c2f920461f1b060701b5c3ed2854d4c7d17d085fa71f0",
	"recheck-format.md":           "9a6739fe2cefd4269033b26f4566a3e1a3ccea6a315ba9e55f1e63d1052fb18a",
	"recheck-limit.md":            "f85034d5d76d6f4fd0f34222c30e82aa7b16571440362975bae0fd8a2a2efff1",
	"recheck-parse.md":            "2da8b546a43f863f331a23d2c26ea9f79bba3538580a82508dc2f33729d1784f",
	"recheck-static-questions.md": "b8388fb37a329d404849d384dcd9100ca15912018a7ab156284187687f719fab",
	"recheck-static-compare.md":   "83a2d07a9c890b9ef6ae6f2d8f5719a5513aedbd3558b5a90a3c177f0f6c982b",
	"recheck-static-format.md":    "0e76ca4396e3a6f321f4100e056c12e91caf2b627522dcc5afdb728d1337846e",
}

const (
	submitSentence = "결함을 하나 확인할 때마다 바로 codeye_submit_finding으로 제출해. 제출하지 않은 결함은 보고서에 남지 않아."
	areasSentence  = "먼저 볼 곳: {areas}. 필요하면 다른 영역의 코드도 따라가서 읽어."
	// The follow-up after a session's time ran out keeps the measured
	// sentence and adds the submission of confirmed defects.
	followupAddition = "확인했지만 아직 codeye_submit_finding으로 제출하지 않은 결함이 있으면 지금 하나씩 제출해. 이미 제출한 결함은 다시 제출하지 마. 제출하지 않은 결함은 보고서에 남지 않아. 새로 찾지 말고, 코드에서 확인한 결함만 제출해."
	answersMeasured  = "이 저장소(현재 디렉터리)의 코드에 대한 질문들이야."
	answersProduct   = "이 저장소의 코드에 대한 질문들이야."
)

// addedAfter is what each text that is not word for word carries after the
// measured bytes ("" for a text sent as measured).
var addedAfter = map[string]string{
	"direct-review.md":           "\n" + submitSentence + "\n\n" + areasSentence + "\n",
	"direct-review-docs.md":      "\n" + submitSentence + "\n\n" + areasSentence + "\n",
	"direct-timeout-followup.md": "\n" + followupAddition + "\n",
}

// TC-1539: every measured text is in the pack byte for byte. A text sent
// as measured hashes to its frozen value; the direct review texts and the
// timeout follow-up are the frozen bytes followed by exactly the stated
// addition; the answers text differs from its frozen bytes in the one
// sentence about the working directory only. Every review-path file is
// pinned as a whole too.
func TestReviewPathTextsAreTheMeasuredBytes(t *testing.T) {
	whole := map[string]string{
		"direct-review.md":           "4c0d4d5ee8a088f808791245acd6f711046911ba019d5170bc463aea703bfcf4",
		"direct-review-docs.md":      "8f122e40a599bb4e9a5a21c16491b058badfe08a8d71c79802a0e7c38fd96b76",
		"direct-timeout-followup.md": "a3cfecbce029317608ded9efdcb851d6548cb2a6c5ee5d9168f4ebf2da1e4d67",
		"direct-wrapup.md":           "59903dcf98f980426bc5513032b96d3e38f9eea99009c4ae1a53185b3dfabbfd",
		"recheck-answers.md":         "7c822c7024ea9ed387377608d614c037d778f0589e65fad4193e9cb7e3ca09b5",
	}
	for file, want := range measuredSHA256 {
		b := mustEmbedded(t, file)
		switch {
		case addedAfter[file] != "":
			add := addedAfter[file]
			if !bytes.HasSuffix(b, []byte(add)) || sha(b[:len(b)-len(add)]) != want {
				t.Errorf("%s: not the measured bytes followed by the stated addition", file)
			}
		case file == "recheck-answers.md":
			if bytes.Count(b, []byte(answersProduct)) != 1 || sha(bytes.Replace(b, []byte(answersProduct), []byte(answersMeasured), 1)) != want {
				t.Errorf("%s: not the measured bytes with the one sentence changed", file)
			}
		default:
			if sha(b) != want {
				t.Errorf("%s: %s, measured %s", file, sha(b), want)
			}
		}
		if w, ok := whole[file]; ok && sha(b) != w {
			t.Errorf("%s: whole file %s, pinned %s", file, sha(b), w)
		}
	}
	if b := mustEmbedded(t, "direct-wrapup.md"); sha(b) != whole["direct-wrapup.md"] {
		t.Errorf("direct-wrapup.md: whole file %s, pinned %s", sha(b), whole["direct-wrapup.md"])
	}
}

// TC-1539: pack.yaml lists the three review-path lists with every text
// name, the static recheck names the shared recheck files for the steps it
// shares, and every review-path file is used by a list and ends with one
// line feed.
func TestReviewPathListed(t *testing.T) {
	m, err := reviewPath()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{
		ListDirect: {TextReview: "direct-review.md", TextReviewDocs: "direct-review-docs.md", TextTimeoutFollowup: "direct-timeout-followup.md", TextWrapUp: "direct-wrapup.md"},
		ListRecheck: {TextQuestions: "recheck-questions.md", TextQuestionsFix: "recheck-questions-fix.md", TextAnswers: "recheck-answers.md",
			TextAnswersLimit: "recheck-answers-limit.md", TextCompare: "recheck-compare.md", TextFormat: "recheck-format.md", TextLimit: "recheck-limit.md", TextParse: "recheck-parse.md"},
		ListRecheckStatic: {TextQuestions: "recheck-static-questions.md", TextQuestionsFix: "recheck-questions-fix.md", TextAnswers: "recheck-answers.md",
			TextAnswersLimit: "recheck-answers-limit.md", TextCompare: "recheck-static-compare.md", TextFormat: "recheck-static-format.md", TextLimit: "recheck-limit.md", TextParse: "recheck-parse.md"},
	}
	if fmt.Sprint(m) != fmt.Sprint(want) {
		t.Fatalf("review_path %v\nwant %v", m, want)
	}
	used := map[string]bool{}
	for _, list := range ReviewPathLists {
		for _, name := range ReviewPathNames(list) {
			file, b, err := ReviewPathFile(list, name)
			if err != nil || !bytes.HasSuffix(b, []byte("\n")) || bytes.HasSuffix(b, []byte("\n\n")) || bytes.ContainsRune(b, '\r') {
				t.Fatalf("%s.%s: %s %v", list, name, file, err)
			}
			text, _ := ReviewPathText(list, name)
			if text != strings.TrimSuffix(string(b), "\n") {
				t.Fatalf("%s.%s: message is not the file without its line feed", list, name)
			}
			used[file] = true
		}
	}
	for file := range measuredSHA256 {
		if !used[file] {
			t.Errorf("%s is in no list", file)
		}
	}
	if len(used) != len(measuredSHA256)+1 {
		t.Errorf("review-path files %v", used)
	}
	if _, err := ReviewPathText(ListDirect, TextQuestions); err == nil {
		t.Fatal("a recheck text read from the direct list")
	}
	if _, err := ReviewPathText("verify", TextReview); err == nil {
		t.Fatal("an unknown list read")
	}
}

// TC-1539: the loader refuses a review_path section that lacks a list or a
// name, repeats one, names a missing file, a role or core file, or one file
// under two names of a list.
func TestReviewPathRefusesBadSections(t *testing.T) {
	pack := string(mustEmbedded(t, "pack.yaml"))
	embedded := func(name string) bool { _, err := files.ReadFile(name); return err == nil }
	if _, err := parseReviewPath([]byte(pack), embedded); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(string) string{
		"missing list": func(s string) string { return strings.Replace(s, "  recheck_static:\n", "  recheck_static_x:\n", 1) },
		"missing name": func(s string) string { return strings.Replace(s, "    wrapup: direct-wrapup.md\n", "", 1) },
		"unknown name": func(s string) string { return strings.Replace(s, "    wrapup:", "    wrap:", 1) },
		"repeated name": func(s string) string {
			return strings.Replace(s, "    wrapup: direct-wrapup.md\n", "    wrapup: direct-wrapup.md\n    wrapup: direct-wrapup.md\n", 1)
		},
		"missing file":         func(s string) string { return strings.Replace(s, "direct-wrapup.md", "direct-wrap.md", 1) },
		"role file":            func(s string) string { return strings.Replace(s, "direct-wrapup.md", "verify.md", 1) },
		"core file":            func(s string) string { return strings.Replace(s, "direct-wrapup.md", "00-core.md", 1) },
		"file under two names": func(s string) string { return strings.Replace(s, "direct-wrapup.md", "direct-review.md", 1) },
		"no section":           func(s string) string { return strings.Replace(s, "review_path:\n", "review_paths:\n", 1) },
		"empty value":          func(s string) string { return strings.Replace(s, "    wrapup: direct-wrapup.md", "    wrapup:", 1) },
	} {
		if _, err := parseReviewPath([]byte(edit(pack)), embedded); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// TC-1540: the existing roles compose the same bytes as before the
// review-path files were added: the role texts for no, one and all six
// ecosystems are pinned, and so are the bytes of every instruction file
// other than pack.yaml and the review-path files. No role selection picks a
// review-path file.
func TestRoleTextsUnchangedByReviewPath(t *testing.T) {
	want := map[string][3]string{
		"environment": {"0a1bf113abfa6dfb1c8f5a6d1d151dd7c486ff858aa6e983c7b6e78ed7276124", "5b4c7e7fa0754dd345c475106f9e4159d32103a04ea0f028d7086ea9c6aa5c68", "23be9d3c685334ac1e339a53bd3a4ee277e98595ac6d04e4d8fbb50c9cfdb80e"},
		"documents":   {"c7c66b8b6c527cc88f4d08cbe163bead20c87320a97338b7eab1d319753aec68", "a8ae0783969ec441efeded6102286a6ba56509b852d617011250f7b84d2bb74c", "8cb4bf1ddd9c3a07083c0625b4125443913216f02f7e24e638f989fb7577d62c"},
		"investigate": {"1e502f745633f19e55d04603f8af38c74e228e96ea42fa0d7b8b216e0e4add0e", "31372a5cdbd4573919c57b9ab0536712cadbe785d0c12380221fa297d712d566", "3998cdca9a1e15d1a881d5ffb508fc7215fe1a9afb966fc89a4e2f2298ba9efd"},
		"interpret":   {"35ad37c036dd3d686f095b8983dfaa46c5460d051bef4e9aa95c7110f6885c4c", "6213d88412ff2ae5fbf356d7b78dfba719a052385a3327f4c1752d2488a0be7c", "32554103ad6402d1e64813f38b2b92b0b1d66202afc6d0df9ee1a4c8545919c4"},
		"leads":       {"6c7f8eaae97ea55c2cebe1198398a09b5505185a758614464133437415f8a1a0", "aebc9ee1bd5abfb6bd357c0e348304dc76036c6223abd06c5b4abfc952d101ac", "c8575402192da7977c111587fa6f0cc60e717e8a09378818da4392ad2f8ef4b6"},
		"triage":      {"40d272e87d19bb3d1385d0fd320355769c294a150e35a2709741cc5bc93f6076", "812e70f27cf3d3def9b991ef31a64c2f915addc263a6faf0113f759014ba571d", "01da955fc3978da3642fbdd8ae7edfc41d0464defd98cd311d50d9d62ed90a62"},
		"verify":      {"27962ceb106702f19cfabcfc52ca851d4a3ac83d3809315afb2a6245024adfaa", "115e0eeaddf92e5e9b44930602e5f663fd20d4672386785695c9a339538195df", "c4b9b1b3ddffc349a0a0ab05834034eed1af4d04152b02576d21f4342a648715"},
		"contract":    {"2c368b44d2ded0b838d8f50a1d281e0a5920c6b2934947c84caac5b2aa802a5d", "d84a512e506fcf8e4555693e58605a89329f5d1b46c837d19594d621c877deae", "2f5af368a910f450f5f0e98d076b8f0ad685102e0d271e95684019f46354fc13"},
	}
	pathFiles := map[string]bool{}
	m, err := reviewPath()
	if err != nil {
		t.Fatal(err)
	}
	for _, names := range m {
		for _, f := range names {
			pathFiles[f] = true
		}
	}
	for i, ecosystems := range [][]string{nil, {"go"}, Languages()} {
		for _, role := range Roles {
			s, err := For(role, ecosystems)
			if err != nil {
				t.Fatal(err)
			}
			if sha([]byte(s.Text)) != want[role][i] {
				t.Errorf("%s %v: role text changed", role, ecosystems)
			}
			for _, f := range s.Files {
				if pathFiles[f] {
					t.Errorf("%s selects review-path file %s", role, f)
				}
			}
		}
	}
	var names []string
	err = fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && p != "pack.yaml" && !pathFiles[p] {
			names = append(names, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s%c", n, 0)
		h.Write(mustEmbedded(t, n))
		h.Write([]byte{0})
	}
	if got := hex.EncodeToString(h.Sum(nil)); len(names) != 26 || got != "8213f3229da527ac515283d2c6eda29b5dde80408488cb65038047a68b7f231d" {
		t.Errorf("instruction files other than the review-path files changed: %d files, %s", len(names), got)
	}
}

// TC-1541: Fill replaces each placeholder in one pass: a substituted value
// that holds a placeholder stays as written, a missing or an extra value is
// refused, and the recheck messages compose the way they were measured (the
// format text inserted without its line feed, the comparison carried whole
// by the answers-limit text).
func TestFillIsOnePass(t *testing.T) {
	compare, _ := ReviewPathText(ListRecheck, TextCompare)
	format, _ := ReviewPathText(ListRecheck, TextFormat)
	claim := "조건 {format} 아래에서 {title}이 바뀐다"
	locs := RenderLocations([]Location{{"a/b.go", 10, 20}, {"c.py", 7, 7}, {"d.rs", 3, 0}})
	if locs != "- a/b.go:10-20\n- c.py:7\n- d.rs:3" || RenderLocations(nil) != "" {
		t.Fatalf("locations %q", locs)
	}
	msg, err := Fill(compare, map[string]string{PlaceTitle: "제목", PlaceClaim: claim, PlaceLocations: locs, PlaceFormat: format})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(msg, claim) != 1 || strings.Count(msg, format) != 1 || !strings.HasSuffix(msg, format) || !strings.Contains(msg, "보고된 위치:\n"+locs+"\n\n") || strings.Contains(strings.Replace(msg, claim, "", 1), "{") {
		t.Fatalf("compare message %q", msg)
	}
	limit, _ := ReviewPathText(ListRecheck, TextAnswersLimit)
	prefixed, err := Fill(limit, map[string]string{PlaceComparison: msg})
	if err != nil || !strings.HasSuffix(prefixed, "\n\n"+msg) || strings.Count(prefixed, claim) != 1 {
		t.Fatalf("limit prefix %q %v", prefixed, err)
	}
	if _, err := Fill(compare, map[string]string{PlaceTitle: "t", PlaceClaim: "c", PlaceLocations: ""}); err == nil {
		t.Fatal("missing {format} accepted")
	}
	if _, err := Fill(format, map[string]string{PlaceTitle: "t"}); err == nil {
		t.Fatal("a value for an absent placeholder accepted")
	}
	if got, err := Fill("a{x}b", map[string]string{}); err != nil || got != "a{x}b" {
		t.Fatal(got, err)
	}
	review, _ := ReviewPathText(ListDirect, TextReview)
	got, err := Fill(review, map[string]string{PlaceAreas: RenderAreas([]string{"internal/api", "cmd/{tool}"})})
	if err != nil || !strings.HasSuffix(got, "\n\n먼저 볼 곳: internal/api, cmd/{tool}. 필요하면 다른 영역의 코드도 따라가서 읽어.") {
		t.Fatalf("%q %v", got, err)
	}
}

// Every review-path text holds exactly the placeholders its step fills.
func TestReviewPathPlaceholders(t *testing.T) {
	want := map[string][]string{
		ListDirect + "." + TextReview:              {PlaceAreas},
		ListDirect + "." + TextReviewDocs:          {PlaceAreas},
		ListRecheck + "." + TextQuestions:          {PlaceTitle, PlaceClaim, PlaceLocations},
		ListRecheck + "." + TextAnswers:            {PlaceQuestions},
		ListRecheck + "." + TextAnswersLimit:       {PlaceComparison},
		ListRecheck + "." + TextCompare:            {PlaceTitle, PlaceClaim, PlaceLocations, PlaceFormat},
		ListRecheck + "." + TextLimit:              {PlaceFormat},
		ListRecheck + "." + TextParse:              {PlaceFormat},
		ListRecheckStatic + "." + TextQuestions:    {PlaceTool, PlaceRule, PlaceMessage, PlacePath, PlaceLine},
		ListRecheckStatic + "." + TextAnswers:      {PlaceQuestions},
		ListRecheckStatic + "." + TextAnswersLimit: {PlaceComparison},
		ListRecheckStatic + "." + TextCompare:      {PlaceTool, PlaceRule, PlaceMessage, PlacePath, PlaceLine, PlaceFormat},
		ListRecheckStatic + "." + TextLimit:        {PlaceFormat},
		ListRecheckStatic + "." + TextParse:        {PlaceFormat},
	}
	for _, list := range ReviewPathLists {
		for _, name := range ReviewPathNames(list) {
			text, err := ReviewPathText(list, name)
			if err != nil {
				t.Fatal(err)
			}
			if got := Placeholders(text); !slices.Equal(got, want[list+"."+name]) {
				t.Errorf("%s.%s: placeholders %v, want %v", list, name, got, want[list+"."+name])
			}
		}
	}
	if _, err := os.Stat("direct-wrapup.md"); err != nil {
		t.Fatal(err)
	}
}
