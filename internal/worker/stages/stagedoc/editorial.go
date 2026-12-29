package stagedoc

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Editorial content may explain a decision, but cannot define one.
// The headline cites its subjects. Every detail cites a supplied location
// or observed command for that exact problem.
type Editorial struct {
	Lead  *Lead  `json:"lead,omitempty"`
	Notes []Note `json:"notes,omitempty"`
}

type Lead struct {
	Heading  string   `json:"heading"`
	Body     string   `json:"body"`
	Subjects []string `json:"subjects"`
}

type Note struct {
	ProblemID string `json:"problem_id"`
	Source    string `json:"source"`
	Topic     string `json:"topic"`
	Heading   string `json:"heading"`
	Impact    string `json:"impact"`
	Cause     string `json:"cause"`
	Action    string `json:"action"`
	Verify    string `json:"verify"`
}

// Data fields, measurements, source fragments and labels belong to the
// fixed template. A rejected paragraph can fall back to the source record.
func EditorialText(text string, max int) bool {
	if text == "" || strings.TrimSpace(text) != text || utf8.RuneCountInString(text) > max || strings.ContainsAny(text, "\x00\r\n<>\x60") {
		return false
	}
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) || unicode.IsNumber(r) }) {
		return false
	}
	lower := strings.ToLower(text)
	for _, s := range []string{"http://", "https://", "confirmed_by_code", "unconfirmed", "reproduced", "not_applicable", "not_done", "critical", "심각도", "우선순위", "재현됨", "재현됐", "재현했", "재현되었", "재현합니다", "재현됩니다", "재현된다", "재현 성공", "재현 완료", "판정 결과", "배포 가능", "안전합니다", "결함 없음", "confirmed by code", "all tests passed", "no issues", "코드로 확인", "고쳐짐", "틀림으로", "문제가 없", "문제없", "모두 정상", "모든 검사", "전부 통과", "점 만점", "%"} {
		if strings.Contains(lower, s) {
			return false
		}
	}
	return true
}

func (l Lead) Valid() bool {
	return EditorialText(l.Heading, 100) && EditorialText(l.Body, 1400) && l.Subjects != nil
}

func (n Note) Valid() bool {
	return n.ProblemID != "" && n.Source != "" && len(n.Source) <= 2048 &&
		EditorialText(n.Topic, 40) && EditorialText(n.Heading, 130) && EditorialText(n.Impact, 600) && EditorialText(n.Cause, 900) && EditorialText(n.Action, 600) && EditorialText(n.Verify, 600)
}

func (d Document) checkEditorial() error {
	for _, c := range d.Conversations {
		e := c.Editorial
		if e == nil {
			continue
		}
		if d.Stage != "summary" || d.Revision == nil || c.Discarded || c.Role != "editor" && c.Role != "writer" || c.Finish == nil || c.Finish.Status != "done" && c.Finish.Status != "partial" || e.Lead == nil && len(e.Notes) == 0 {
			return errors.New("editorial content without accepted assignment")
		}
		if h := e.Lead; h != nil {
			if c.Role != "editor" || !h.Valid() || !slices.Equal(h.Subjects, c.Share) {
				return errors.New("invalid editorial lead")
			}
			seen := map[string]bool{}
			for _, id := range h.Subjects {
				if seen[id] || !slices.Contains(c.Share, id) {
					return errors.New("unassigned editorial subject")
				}
				seen[id] = true
			}
		}
		seen := map[string]bool{}
		for _, n := range e.Notes {
			if !n.Valid() || !slices.Contains(c.Share, n.ProblemID) || seen[n.ProblemID] {
				return errors.New("unassigned editorial detail")
			}
			seen[n.ProblemID] = true
		}
	}
	return nil
}
