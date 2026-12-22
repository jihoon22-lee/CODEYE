package checklist

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Edit is the whole list as a person left it: the items and recipes to keep,
// and the items to take out.
type Edit struct {
	Items   []EditItem    `json:"items"`
	Removed []EditRemoved `json:"removed"`
	Recipes []EditRecipe  `json:"recipes"`
}

// EditItem is an item of an edit. Without an ID it is a new one; with the ID
// of a removed item it is put back.
type EditItem struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Name       string  `json:"name"`
	HowToCheck string  `json:"how_to_check"`
	Location   *string `json:"location"`
}

type EditRemoved struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type EditRecipe struct {
	ComponentID string   `json:"component_id"`
	Install     string   `json:"install"`
	Build       string   `json:"build"`
	Test        string   `json:"test"`
	Start       string   `json:"start"`
	ReadyCheck  string   `json:"ready_check"`
	Stop        string   `json:"stop"`
	Settings    []string `json:"settings"`
	Services    []string `json:"services"`
}

// Why a part of an edit is refused.
const (
	FaultRequired     = "required"
	FaultInvalid      = "invalid"
	FaultTwice        = "duplicate"
	FaultUnknown      = "unknown"
	FaultLeftOut      = "left_out"
	FaultTooLong      = "too_long"
	FaultTooMany      = "too_many"
	FaultSecret       = "secret_value"
	FaultSettingValue = "setting_value"
)

// Fault is one part of an edit that is refused: its place in the edit, like
// items[3].name, and why. It never repeats a value.
type Fault struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// maxFaults bounds the answer to an edit that is wrong all over.
const maxFaults = 50

var (
	idForm       = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	locationForm = regexp.MustCompile(`^[^/\s\\:][^\\:]*:[1-9][0-9]*(-[1-9][0-9]*)?$`)
	wordForm     = regexp.MustCompile(`[a-z0-9]+`)
)

const maxID = 120

// Apply puts the edit on top of newest, the revision the person read. Every
// item of newest has to be in it, kept or taken out, so that nothing gets
// lost without being asked for. What stays as it was is not looked at again.
func (e Edit) Apply(newest Content) (Content, []Fault) {
	w := &writer{newest: newest.Whole(), ids: map[string]bool{}}
	if len(e.Items) > MaxItems {
		w.fault("items", FaultTooMany)
	}
	if len(e.Removed) > MaxRemoved {
		w.fault("removed", FaultTooMany)
	}
	if len(e.Recipes) > MaxRecipes {
		w.fault("recipes", FaultTooMany)
	}
	if len(w.faults) > 0 {
		return Content{}, w.faults
	}
	for _, x := range e.Items {
		w.known(x.ID)
	}
	for i, x := range e.Items {
		w.item(fmt.Sprintf("items[%d]", i), x)
	}
	for i, x := range e.Removed {
		w.remove(fmt.Sprintf("removed[%d]", i), x)
	}
	for _, x := range w.newest.Items {
		if w.out.item(x.ID) == nil && w.out.removed(x.ID) == nil {
			w.fault(x.ID, FaultLeftOut)
		}
	}
	for _, x := range w.newest.Removed {
		if w.out.item(x.ID) == nil && w.out.removed(x.ID) == nil {
			w.fault(x.ID, FaultLeftOut)
		}
	}
	for i, x := range e.Recipes {
		w.recipe(fmt.Sprintf("recipes[%d]", i), x)
	}
	if len(w.faults) == 0 && w.out.size() > MaxBytes {
		w.fault("items", FaultTooLong)
	}
	if len(w.faults) > 0 {
		return Content{}, w.faults[:min(len(w.faults), maxFaults)]
	}
	return w.out.Whole(), nil
}

type writer struct {
	newest Content
	out    Content
	// ids are the ones a new item cannot take.
	ids    map[string]bool
	faults []Fault
}

func (w *writer) fault(field, reason string) { w.faults = append(w.faults, Fault{field, reason}) }

func (w *writer) known(id string) { w.ids[id] = true }

// text checks a text a person wrote and is it as it is stored. A command may
// hold no secret value, a sentence nothing that looks like a credential.
func (w *writer) text(field, s string, command bool) string {
	s = clean(s)
	hidden := maskText(s)
	if command {
		hidden = maskCommand(s)
	}
	switch {
	case len(s) > MaxEntryBytes:
		w.fault(field, FaultTooLong)
	case hidden != s:
		w.fault(field, FaultSecret)
	}
	return s
}

func (w *writer) item(at string, x EditItem) {
	old := w.newest.item(x.ID)
	back := w.newest.removed(x.ID)
	if x.ID != "" && w.out.item(x.ID) != nil {
		w.fault(at+".id", FaultTwice)
		return
	}
	next := Item{Kind: x.Kind, Name: clean(x.Name), HowToCheck: clean(x.HowToCheck), Origin: ByUser}
	switch {
	case old != nil:
		next.ID, next.Location, next.Origin, next.Edited, next.Missing = old.ID, old.Location, old.Origin, old.Edited, old.Missing
	case back != nil:
		next.ID, next.Location, next.Origin, next.Edited = back.ID, back.Location, back.Origin, true
	case x.ID != "":
		if len(x.ID) > maxID || !idForm.MatchString(x.ID) {
			w.fault(at+".id", FaultInvalid)
		}
		next.ID = x.ID
	}
	if x.Location != nil && clean(*x.Location) != next.Location {
		next.Location, next.Missing = w.text(at+".location", *x.Location, false), ""
		if next.Location != "" && !locationForm.MatchString(next.Location) {
			w.fault(at+".location", FaultInvalid)
		}
	}
	if old == nil || !next.sameWords(*old) {
		if old != nil {
			next.Edited = true
		}
		if !slices.Contains(Kinds, next.Kind) {
			w.fault(at+".kind", FaultInvalid)
		}
		for _, f := range []struct{ name, text string }{{"name", next.Name}, {"how_to_check", next.HowToCheck}} {
			if w.text(at+"."+f.name, f.text, false); f.text == "" {
				w.fault(at+"."+f.name, FaultRequired)
			}
		}
	}
	if next.ID == "" {
		next.ID = w.name(next)
	}
	w.known(next.ID)
	w.out.Items = append(w.out.Items, next)
}

// name makes the id of a new item from the letters of its name, or from its
// kind when the name has none.
func (w *writer) name(x Item) string {
	words := wordForm.FindAllString(strings.ToLower(x.Name), 6)
	id := strings.Join(words, "-")
	if len(id) > 60 {
		id = strings.Trim(id[:60], "-")
	}
	if id == "" {
		id = strings.ReplaceAll(x.Kind, "_", "-") + "-added"
	}
	if !idForm.MatchString(id) {
		id = "added"
	}
	taken := func(id string) bool {
		return w.ids[id] || w.newest.item(id) != nil || w.newest.removed(id) != nil
	}
	free := id
	for n := 2; taken(free); n++ {
		free = fmt.Sprintf("%s-%d", id, n)
	}
	return free
}

func (w *writer) remove(at string, x EditRemoved) {
	if w.out.item(x.ID) != nil || w.out.removed(x.ID) != nil {
		w.fault(at+".id", FaultTwice)
		return
	}
	if was := w.newest.removed(x.ID); was != nil {
		w.out.Removed = append(w.out.Removed, *was)
		return
	}
	old := w.newest.item(x.ID)
	if old == nil {
		w.fault(at+".id", FaultUnknown)
		return
	}
	w.out.Removed = append(w.out.Removed, Removed{Item: *old, Reason: w.text(at+".reason", x.Reason, false), RemovedBy: ByUser})
}

func (w *writer) recipe(at string, x EditRecipe) {
	if w.out.recipe(x.ComponentID) != nil {
		w.fault(at+".component_id", FaultTwice)
		return
	}
	next := Recipe{ComponentID: x.ComponentID, Install: clean(x.Install), Build: clean(x.Build), Test: clean(x.Test), Start: clean(x.Start), ReadyCheck: clean(x.ReadyCheck), Stop: clean(x.Stop),
		Settings: filled(x.Settings), Services: filled(x.Services), Origin: ByUser}
	if old := w.newest.recipe(x.ComponentID); old != nil && len(next.differs(*old)) == 0 {
		w.out.Recipes = append(w.out.Recipes, *old)
		return
	}
	if len(x.ComponentID) > maxID || !idForm.MatchString(x.ComponentID) {
		w.fault(at+".component_id", FaultInvalid)
	}
	size := 0
	for _, c := range next.commands() {
		size += len(w.text(at+"."+c.name, *c.text, true))
	}
	for i, s := range next.Services {
		size += len(w.text(fmt.Sprintf("%s.services[%d]", at, i), s, true))
	}
	for i, s := range next.Settings {
		size += len(s)
		if setting(s) != s {
			w.fault(fmt.Sprintf("%s.settings[%d]", at, i), FaultSettingValue)
		} else {
			w.text(fmt.Sprintf("%s.settings[%d]", at, i), s, false)
		}
	}
	switch {
	case next.empty():
		w.fault(at, FaultRequired)
	case size > MaxEntryBytes:
		w.fault(at, FaultTooLong)
	}
	w.out.Recipes = append(w.out.Recipes, next)
}

// filled are the texts of l that hold something, once each.
func filled(l []string) []string {
	out := []string{}
	for _, s := range l {
		if s = clean(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
