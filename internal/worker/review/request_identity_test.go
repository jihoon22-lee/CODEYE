package review

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// The requests of every run without a pull-request change context keep
// their bytes: testdata/request-digests.json pins the request digest and
// size of every call in the regenerated example records (which
// TestReviewExampleRecords and its siblings rebuild byte for byte from the
// fixtures). A change that only adds pull-request input may move the pack
// version and digest of these records, never a request.
func TestRequestsWithoutChangeContextKeepTheirBytes(t *testing.T) {
	type pinned struct {
		Example       string `json:"example"`
		Call          int    `json:"call"`
		RequestSHA256 string `json:"request_sha256"`
		RequestBytes  int64  `json:"request_bytes"`
	}
	var pins []pinned
	if err := json.Unmarshal(mustRead(t, filepath.Join("testdata", "request-digests.json")), &pins); err != nil {
		t.Fatal(err)
	}
	if len(pins) < 20 {
		t.Fatalf("only %d pinned requests", len(pins))
	}
	records := map[string][]struct {
		RequestSHA256 string `json:"request_sha256"`
		RequestBytes  int64  `json:"request_bytes"`
	}{}
	for _, p := range pins {
		if _, ok := records[p.Example]; !ok {
			raw, err := os.ReadFile(filepath.Join(exampleDir, filepath.FromSlash(p.Example)))
			if err != nil {
				t.Fatal(err)
			}
			var rec struct {
				Calls []struct {
					RequestSHA256 string `json:"request_sha256"`
					RequestBytes  int64  `json:"request_bytes"`
				} `json:"calls"`
			}
			if err := json.Unmarshal(raw, &rec); err != nil {
				t.Fatal(err)
			}
			records[p.Example] = make([]struct {
				RequestSHA256 string `json:"request_sha256"`
				RequestBytes  int64  `json:"request_bytes"`
			}, len(rec.Calls))
			for i, c := range rec.Calls {
				records[p.Example][i].RequestSHA256, records[p.Example][i].RequestBytes = c.RequestSHA256, c.RequestBytes
			}
		}
		calls := records[p.Example]
		if p.Call >= len(calls) || calls[p.Call].RequestSHA256 != p.RequestSHA256 || calls[p.Call].RequestBytes != p.RequestBytes {
			t.Errorf("%s call %d: the request changed", p.Example, p.Call)
		}
	}
	// Every call of every example record is pinned, so a record or role
	// added later cannot escape the check (a slice plan has no calls).
	pinnedCall := map[string]bool{}
	for _, p := range pins {
		pinnedCall[p.Example+"#"+strconv.Itoa(p.Call)] = true
	}
	err := filepath.WalkDir(exampleDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".json" {
			return err
		}
		var rec struct {
			Calls []json.RawMessage `json:"calls"`
		}
		if err := json.Unmarshal(mustRead(t, path), &rec); err != nil {
			return err
		}
		rel, _ := filepath.Rel(exampleDir, path)
		for i := range rec.Calls {
			if !pinnedCall[filepath.ToSlash(rel)+"#"+strconv.Itoa(i)] {
				t.Errorf("%s call %d is not pinned", filepath.ToSlash(rel), i)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
