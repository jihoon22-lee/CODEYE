package postgres

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// The languages of a report come from two structured fields only; a body that
// is odd, too large or unreadable never fails the whole answer, and a report
// once decoded is not read again. These run without a database.

func TestReportLanguagesReadsOnlyItsTwoFields(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"both sections": {`{"environment":{"modules":[{"ecosystem":"go","in_scope":true},{"ecosystem":"python","in_scope":false}]},
			"static_analysis":{"languages":[{"ecosystem":"javascript"},{"ecosystem":"any"},{"ecosystem":null}]}}`, []string{"go", "javascript"}},
		"old report without the sections": {`{"schema_version":"0.1","findings":[]}`, nil},
		"text with a NUL escape elsewhere":  {`{"summary":"a\u0000b","environment":{"modules":[{"ecosystem":"rust","in_scope":true}]}}`, []string{"rust"}},
		"invalid UTF-8 elsewhere":           {"{\"summary\":\"\xff\xfe\",\"static_analysis\":{\"languages\":[{\"ecosystem\":\"java\"}]}}", []string{"java"}},
		"sections of another shape":         {`{"environment":"none","static_analysis":{"languages":"x"}}`, nil},
		"not JSON":                          {`{"environment":`, nil},
		"a name outside the vocabulary":     {`{"static_analysis":{"languages":[{"ecosystem":"Go Lang"}]}}`, nil},
	} {
		if got := reportLanguages([]byte(c.body)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestLanguagesOfSkipsLargeBodiesAndReadsEachReportOnce(t *testing.T) {
	bodies := map[string]string{
		"r1": `{"environment":{"modules":[{"ecosystem":"python","in_scope":true}]}}`,
		"r2": `{"static_analysis":{"languages":[{"ecosystem":"go"}]}}`,
		"r3": `{"summary":"` + strings.Repeat("x", 64) + `"}`,
	}
	reads := map[string]int{}
	read := func(r reportRef) ([]byte, error) {
		reads[r.RunID]++
		return []byte(bodies[r.RunID]), nil
	}
	refs := []reportRef{{RunID: "r1", Revision: 1, Size: 70}, {RunID: "r2", Revision: 2, Size: 60}, {RunID: "big", Revision: 1, Size: MaxLanguageReportBytes + 1}, {RunID: "r3", Revision: 1, Size: 80}}
	var cache languageCache
	for i := 0; i < 2; i++ {
		got, err := languagesOf(refs, read, &cache)
		if err != nil || !reflect.DeepEqual(got, []string{"go", "python"}) {
			t.Fatalf("call %d: %v %v", i, got, err)
		}
	}
	if !reflect.DeepEqual(reads, map[string]int{"r1": 1, "r2": 1, "r3": 1}) {
		t.Fatalf("bodies read %v: an oversized body is never read and the second call reads none", reads)
	}
	// A new revision of the same run is another report and is read.
	if _, err := languagesOf([]reportRef{{RunID: "r1", Revision: 2, Size: 70}}, read, &cache); err != nil || reads["r1"] != 2 {
		t.Fatalf("new revision: reads %v err %v", reads, err)
	}
	// A failed read is an error for the caller, which then leaves the languages out.
	if _, err := languagesOf([]reportRef{{RunID: "r9", Revision: 1}}, func(reportRef) ([]byte, error) { return nil, errors.New("down") }, &cache); err == nil {
		t.Fatal("a failed read was not reported")
	}
}

func TestLanguageCacheStaysBounded(t *testing.T) {
	var cache languageCache
	for i := 0; i < languageCacheEntries+5; i++ {
		cache.put(reportRef{RunID: "r", Revision: i}, nil)
	}
	if n := len(cache.entries); n > languageCacheEntries {
		t.Fatalf("cache holds %d entries", n)
	}
}
