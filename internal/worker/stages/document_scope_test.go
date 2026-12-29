package stages

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

func TestDocumentReadingAndQuotesAgree(t *testing.T) {
	for _, kind := range []string{"unlisted", "corrected", "insists", "folder", "changed citation"} {
		t.Run(kind, func(t *testing.T) {
			const file = "docs/usage.md"
			const rule = "게시하면 읽는 사람에게 보인다"
			r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
				if c.stage != "documents" {
					return analyse(c)
				}
				skip := object{"path": file, "result": "skipped", "note": "별도 사용 안내"}
				read := object{"path": file, "result": "read", "note": "게시 시점만 확인"}
				if _, refused := c.try("record", object{"list": "files", "entry": read}); !refused {
					t.Error("accepted unread file")
				}
				if strings.Contains(c.texts[0], "원문과 조항") {
					if kind == "changed citation" {
						c.use("read_file", object{"path": file, "start_line": 1, "end_line": 1})
						c.record("files", read)
					} else if kind == "folder" {
						c.record("files", object{"path": "docs/", "result": "skipped", "note": "안내서 폴더"})
					} else {
						c.record("files", skip)
					}
					return c.finish("done", "", "")
				}
				c.use("read_file", object{"path": "README.md", "start_line": 1, "end_line": 1})
				c.record("files", object{"path": "README.md", "result": "read", "note": "게시 기능"})
				c.use("read_file", object{"path": file, "start_line": 1, "end_line": 1})
				entry := object{"id": "public", "location": file + ":1", "kind": "feature", "text": rule}
				cite := object{"list": "promises", "entry": entry, "quote": rule}
				c.use("record", cite)
				switch kind {
				case "corrected", "insists":
					c.record("files", skip)
				case "folder":
					c.record("files", object{"path": "docs/", "result": "read", "note": "게시 시점"})
					return c.finish("done", "", "")
				case "changed citation":
					entry["location"] = "README.md:1"
					c.use("record", cite)
					return c.finish("done", "", "")
				}
				msg, refused := c.try("finish", object{"status": "done"})
				if !refused || !strings.Contains(msg, file) {
					t.Error("no targeted correction")
					return opencode.Reply{Text: "끝"}
				}
				if kind == "corrected" {
					c.record("files", read)
					return c.finish("done", "", "")
				}
				for i := 0; i <= finishRefusals; i++ {
					if _, refused := c.try("finish", object{"status": "done"}); !refused {
						return opencode.Reply{Text: "끝"}
					}
				}
				t.Error("kept asking a reader")
				return opencode.Reply{}
			})
			r.project(map[string]string{"README.md": rule + "\n", file: rule + "\n", "app/main.py": "1\n2\n3\n"})
			r.peer()
			r.run(stageTask("environment"))
			r.run(stageTask("documents"))
			d, part := r.docs["documents"], r.parts["documents"]
			if len(d.Requirements) != 1 || len(part.Lists["promises"]) != 1 {
				t.Fatalf("lost or duplicated the verified requirement")
			}
			want := guide.StatusDone
			if kind == "unlisted" || kind == "insists" {
				want = guide.StatusPartial
			}
			if part.Status != want {
				t.Errorf("got %q (%s), want %q", part.Status, part.Reason, want)
			}
			for _, row := range part.Lists["files"] {
				e := guide.Entry(row)
				if !guide.Covers(e.Str("path"), file) || e.Str("result") != "read" {
					continue
				}
				if kind != "changed citation" && kind != "folder" && !strings.Contains(e.Str("note"), "별도 사용 안내") {
					t.Errorf("lost the reason for skipping: %s", e.Str("note"))
				}
				if want == guide.StatusPartial && (!strings.Contains(e.Str("note"), "인용") || part.Reason == "") {
					t.Error("did not qualify partial coverage")
				}
				return
			}
			t.Error("none of the reading records cover the cited document")
		})
	}
}

func TestReadingNotesUseMostSpecificVerifiedSource(t *testing.T) {
	files := []guide.Entry{
		{"path": ".", "result": "read"},
		{"path": "guide/", "result": "skipped"},
		{"path": "guide/start.md", "result": "read"},
		{"path": "changes.md", "result": "skipped"},
	}
	var refs []stagedoc.RequirementSource
	for _, loc := range []string{"guide/start.md:1", "guide/start.md:7", "guide/faq/usage.md:9", "guide/faq/usage.md:11", "guide-other/next.md:2", "changes.md:7", "top.md:2"} {
		refs = append(refs, stagedoc.RequirementSource{Location: loc, QuoteSHA256: strings.Repeat("b", 64)})
	}
	refs = append(refs, stagedoc.RequirementSource{Location: "guide/old.md:1"})
	for range 2 {
		got := missingReadingNotes(files, refs)
		if !slices.Equal(got, []string{"changes.md", "guide/faq/usage.md"}) {
			t.Errorf("missing notes: %v", got)
		}
		slices.Reverse(files)
	}
}
