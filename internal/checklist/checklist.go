// Package checklist is the checklist and the run recipes a project keeps
// between analyses (docs/EXECUTION.md#점검-목록과-실행-방법의-저장): what a
// revision holds, how the result of an analysis is put on top of it (Merge),
// how a person's edit is (Edit.Apply), and what neither may store.
//
// A person's word wins: an analysis changes only the place of an item a
// person wrote, never brings back one a person took out, and replaces a
// recipe a person wrote only when one of its commands failed.
package checklist

import (
	"encoding/json"
	"slices"
)

// Bounds of one revision.
const (
	// MaxItems is how many items a list has.
	MaxItems = 200
	// MaxRemoved is how many taken-out items it remembers.
	MaxRemoved = 400
	// MaxRecipes is how many components have a recipe.
	MaxRecipes = 50
	// MaxEntryBytes bounds one item or recipe as JSON, as the result form's
	// recorder bounds one entry.
	MaxEntryBytes = 16 << 10
	// MaxBytes bounds a revision as JSON: a worker receives it, with the
	// changed files, in one message.
	MaxBytes = 512 << 10
)

// Who made an item, took it out or wrote a recipe.
const (
	ByAnalysis = "analysis"
	ByUser     = "user"
)

// Kinds are the kinds of an item, in the order they are shown.
var Kinds = []string{"feature", "screen", "api", "command", "risky_code"}

// Item is one thing every analysis checks.
type Item struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	HowToCheck string `json:"how_to_check"`
	// Location is path:line or path:first-last, "" until an analysis found
	// the place of an item a person added.
	Location string `json:"location"`
	Origin   string `json:"origin"`
	// Edited: a person changed or put back what an analysis made.
	Edited bool `json:"edited"`
	// Missing is why the last analysis did not find the item in the code.
	Missing string `json:"missing"`
}

// Owned reports an item whose words are a person's.
func (i Item) Owned() bool { return i.Origin == ByUser || i.Edited }

func (i Item) sameWords(o Item) bool {
	return i.Kind == o.Kind && i.Name == o.Name && i.HowToCheck == o.HowToCheck
}

// Removed is an item taken out of the list, as it was.
type Removed struct {
	Item
	Reason    string `json:"reason"`
	RemovedBy string `json:"removed_by"`
}

// Recipe is how a component is installed, built, tested and run.
type Recipe struct {
	ComponentID string   `json:"component_id"`
	Install     string   `json:"install"`
	Build       string   `json:"build"`
	Test        string   `json:"test"`
	Start       string   `json:"start"`
	ReadyCheck  string   `json:"ready_check"`
	Stop        string   `json:"stop"`
	Settings    []string `json:"settings"`
	Services    []string `json:"services"`
	Origin      string   `json:"origin"`
	// Change is how it differs from the recipe an analysis replaced, nil
	// when it replaced none.
	Change *RecipeChange `json:"change"`
}

// RecipeChange says what an analysis changed in a recipe and which commands
// of the one before had failed.
type RecipeChange struct {
	Fields []string        `json:"fields"`
	Failed []FailedCommand `json:"failed"`
}

// FailedCommand is a command of a recipe that failed in an analysis. Field
// is the recipe's field it stands in, ExitCode nil when a signal ended it.
type FailedCommand struct {
	Field    string `json:"field"`
	Command  string `json:"command"`
	ExitCode *int   `json:"exit_code"`
	Note     string `json:"note"`
}

// commands are the recipe's fields that hold a command or a text, in order.
func (r *Recipe) commands() []struct {
	name string
	text *string
} {
	return []struct {
		name string
		text *string
	}{{"install", &r.Install}, {"build", &r.Build}, {"test", &r.Test}, {"start", &r.Start}, {"ready_check", &r.ReadyCheck}, {"stop", &r.Stop}}
}

// differs are the names of the fields in which two recipes differ.
func (r Recipe) differs(o Recipe) []string {
	var out []string
	theirs := o.commands()
	for i, c := range r.commands() {
		if *c.text != *theirs[i].text {
			out = append(out, c.name)
		}
	}
	if !slices.Equal(r.Settings, o.Settings) {
		out = append(out, "settings")
	}
	if !slices.Equal(r.Services, o.Services) {
		out = append(out, "services")
	}
	return out
}

func (r Recipe) empty() bool {
	return !slices.ContainsFunc(r.commands(), func(c struct {
		name string
		text *string
	}) bool {
		return *c.text != ""
	}) && len(r.Services) == 0
}

// Content is one revision.
type Content struct {
	Items   []Item    `json:"items"`
	Removed []Removed `json:"removed"`
	Recipes []Recipe  `json:"recipes"`
}

func (c Content) item(id string) *Item {
	if i := slices.IndexFunc(c.Items, func(x Item) bool { return x.ID == id }); i >= 0 {
		return &c.Items[i]
	}
	return nil
}

func (c Content) removed(id string) *Removed {
	if i := slices.IndexFunc(c.Removed, func(x Removed) bool { return x.ID == id }); i >= 0 {
		return &c.Removed[i]
	}
	return nil
}

func (c Content) recipe(component string) *Recipe {
	if i := slices.IndexFunc(c.Recipes, func(x Recipe) bool { return x.ComponentID == component }); i >= 0 {
		return &c.Recipes[i]
	}
	return nil
}

// Whole is c with every list there, never null.
func (c Content) Whole() Content {
	out := Content{Items: append([]Item{}, c.Items...), Removed: append([]Removed{}, c.Removed...), Recipes: append([]Recipe{}, c.Recipes...)}
	for i := range out.Recipes {
		r := &out.Recipes[i]
		r.Settings, r.Services = append([]string{}, r.Settings...), append([]string{}, r.Services...)
		if r.Change != nil {
			r.Change = &RecipeChange{Fields: append([]string{}, r.Change.Fields...), Failed: append([]FailedCommand{}, r.Change.Failed...)}
		}
	}
	return out
}

// Encode writes a revision as it is stored.
func (c Content) Encode() ([]byte, error) { return json.Marshal(c.Whole()) }

// Same reports two revisions with the same content.
func (c Content) Same(o Content) bool {
	a, err1 := c.Encode()
	b, err2 := o.Encode()
	return err1 == nil && err2 == nil && string(a) == string(b)
}

func (c Content) size() int {
	b, _ := c.Encode()
	return len(b)
}

// Saved is a project's newest revision as an analysis starts from it.
type Saved struct {
	Revision int64 `json:"revision"`
	Content
	// Complete: the checklist stage that last went through the list ended
	// done.
	Complete bool `json:"complete"`
	// Compared: Changes are the files that differ from the source of that
	// analysis. Without it nothing is known about them.
	Compared bool         `json:"compared"`
	Changes  []FileChange `json:"changes"`
	// MoreChanges is how many more there are.
	MoreChanges int `json:"more_changes"`
	// Earlier is what that analysis left open and read: nil without one whose
	// report can be read, and for a run of a part of the project or of a pull
	// request.
	Earlier *Earlier `json:"earlier,omitempty"`
}
