package guide

import (
	"fmt"
	"slices"
)

// Start is what a list begins with when the project keeps it from one
// analysis to the next (docs/EXECUTION.md#점검-목록과-실행-방법의-저장).
type Start struct {
	List string
	// Entries stand in the list from the start.
	Entries []Entry
	// Find are kept entries whose place is not known any more: each has to
	// be recorded with a place or taken out. Gone are those an earlier
	// analysis did not find: they may come back.
	Find, Gone []string
	// Own are the fields a person wrote, by id: they stay as they are.
	Own map[string]Entry
	// Refuse says why an id may not be recorded.
	Refuse map[string]string
	// Most is how many entries the list holds (0: no bound of its own).
	Most int
}

// Start begins the stage from what the project keeps. An entry that does not
// fit the form is one to find again.
func (b *Book) Start(s Start) {
	s.Find = slices.Clone(s.Find)
	for _, e := range s.Entries {
		if b.Preset(s.List, []Entry{e}) > 0 {
			s.Find = append(s.Find, e.Str("id"))
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.preset[s.List] == nil {
		b.preset[s.List] = map[string]bool{}
	}
	for _, id := range slices.Concat(s.Find, s.Gone) {
		b.preset[s.List][b.keyOf(s.List, id)] = true
	}
	b.start = s
}

// owned puts a person's words back into an entry and reports whether the
// model had written others.
func (b *Book) owned(list string, e Entry) bool {
	if list != b.start.List {
		return false
	}
	changed := false
	for name, v := range b.start.Own[e.Str("id")] {
		changed = changed || e[name] != v
		e[name] = v
	}
	return changed
}

// barred is why an entry of a kept list is not taken.
func (b *Book) barred(list, id string, known bool) []Fault {
	if b.start.List == "" || list != b.start.List {
		return nil
	}
	if why, ok := b.start.Refuse[id]; ok {
		return []Fault{{"id", why}}
	}
	if !known && b.start.Most > 0 && len(b.lists[list]) >= b.start.Most {
		return []Fault{{"list", fmt.Sprintf("이 목록은 %d개까지다. 같은 코드가 처리하는 것끼리 묶어 그 id로 다시 기록한다", b.start.Most)}}
	}
	return nil
}

func (b *Book) keyOf(list, id string) string { return Entry{"id": id}.key(b.stage.Records[list]) }

// began reports an id the stage started with.
func (b *Book) began(list, id string) bool { return b.preset[list][b.keyOf(list, id)] }

// Unfound are the entries to find again that nothing was recorded for.
func (b *Book) Unfound() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(b.start.Find), func(id string) bool {
		return b.has(b.start.List, id) || b.has(counterpart[b.start.List], id)
	})
}

// Recorded is how many of the entries a conversation wrote.
func (b *Book) Recorded() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, l := range b.lists {
		for _, k := range l {
			if k.hand > 0 {
				n++
			}
		}
	}
	return n
}

// UnfoundGap words entries nothing was recorded for.
func UnfoundGap(ids []string) []Gap {
	if len(ids) == 0 {
		return nil
	}
	return []Gap{{What: "위치를 다시 찾지 않은 항목", Names: ids}}
}
