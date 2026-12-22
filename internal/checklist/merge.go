package checklist

import (
	"slices"
	"strings"
)

// Result is what one analysis of the whole project found, as its report has
// it.
type Result struct {
	// Items are the checklist it worked through: id, kind, name, how to
	// check and place.
	Items []Item
	// Removed are the items it took out, with the reason, by id.
	Removed map[string]string
	// Recipes are the ways that worked in it.
	Recipes []Recipe
	// Failed are the commands of its build stage that failed. Field is empty.
	Failed []FailedCommand
	// Components are the parts it found in the project; nil when it did not
	// go through all of them.
	Components []string
}

// Merge puts the result of an analysis on top of newest, the newest
// revision. base is the revision the analysis started from, nil when nothing
// was saved then: what differs between the two a person changed while the
// analysis ran, and that change stays.
func Merge(base, newest *Content, r Result) Content {
	if base == nil {
		base = &Content{}
	}
	if newest == nil {
		newest = &Content{}
	}
	out := Content{}
	out.items(*base, newest.Whole(), r)
	out.recipes(*base, newest.Whole(), r)
	out.fit()
	return out.Whole()
}

func (c *Content) items(base, newest Content, r Result) {
	found := map[string]Item{}
	for _, x := range r.Items {
		found[x.ID] = masked(x)
	}
	c.Removed = newest.Removed
	for _, old := range newest.Items {
		started := base.item(old.ID)
		x, here := found[old.ID]
		why, gone := r.Removed[old.ID]
		switch {
		case here:
			if !old.Owned() {
				old.Kind, old.Name, old.HowToCheck = x.Kind, x.Name, x.HowToCheck
			}
			if started == nil || started.Location == old.Location {
				old.Location = x.Location
			}
			old.Missing = ""
		case gone && old.Owned():
			old.Missing = maskText(why)
		case gone:
			c.Removed = append(c.Removed, Removed{Item: old, Reason: maskText(why), RemovedBy: ByAnalysis})
			continue
		}
		c.Items = append(c.Items, old)
	}
	for _, x := range r.Items {
		x = masked(x)
		if c.item(x.ID) != nil || len(c.Items) >= MaxItems {
			continue
		}
		if was := c.removed(x.ID); was != nil {
			if was.RemovedBy == ByUser {
				continue
			}
			c.Removed = slices.DeleteFunc(slices.Clone(c.Removed), func(o Removed) bool { return o.ID == x.ID })
		}
		x.Origin, x.Edited, x.Missing = ByAnalysis, false, ""
		c.Items = append(c.Items, x)
	}
}

func masked(x Item) Item {
	x.Name, x.HowToCheck = maskText(x.Name), maskText(x.HowToCheck)
	return x
}

func (c *Content) recipes(base, newest Content, r Result) {
	made := Content{Recipes: slices.Clone(r.Recipes)}
	for i := range made.Recipes {
		made.Recipes[i] = made.Recipes[i].stored()
	}
	for _, old := range newest.Recipes {
		started := base.recipe(old.ComponentID)
		x := made.recipe(old.ComponentID)
		if x == nil {
			// The component is no part of the project any more.
			if old.Origin == ByAnalysis && len(made.Recipes) > 0 && r.Components != nil && !slices.Contains(r.Components, old.ComponentID) {
				continue
			}
			c.Recipes = append(c.Recipes, old)
			continue
		}
		fields, failed := x.differs(old), old.failed(r.Failed)
		during := started == nil || len(started.differs(old)) > 0
		if len(fields) == 0 || old.Origin == ByUser && (during || len(failed) == 0) {
			c.Recipes = append(c.Recipes, old)
			continue
		}
		x.Origin, x.Change = ByAnalysis, &RecipeChange{Fields: fields, Failed: failed}
		c.Recipes = append(c.Recipes, *x)
	}
	for _, x := range made.Recipes {
		if c.recipe(x.ComponentID) == nil && len(c.Recipes) < MaxRecipes {
			x.Origin, x.Change = ByAnalysis, nil
			c.Recipes = append(c.Recipes, x)
		}
	}
}

// stored is a recipe as it is kept: names of settings only, no secret value.
func (r Recipe) stored() Recipe {
	for _, c := range r.commands() {
		*c.text = maskCommand(clean(*c.text))
	}
	names := []string{}
	for _, s := range r.Settings {
		if s = maskText(setting(clean(s))); s != "" && !slices.Contains(names, s) {
			names = append(names, s)
		}
	}
	services := []string{}
	for _, s := range r.Services {
		if s = maskCommand(clean(s)); s != "" && !slices.Contains(services, s) {
			services = append(services, s)
		}
	}
	r.Settings, r.Services = names, services
	return r
}

// shortCommand is the shortest command looked for inside another: below it a
// match says nothing.
const shortCommand = 3

// failed are the recipe's commands that failed among those of an analysis. A
// stage runs a recipe's command with its own around it (a directory, the
// environment), so it is looked for in the line.
func (r Recipe) failed(all []FailedCommand) []FailedCommand {
	out := []FailedCommand{}
	look := func(field, text string) {
		text = oneLine(text)
		if len(text) < shortCommand {
			return
		}
		for _, f := range all {
			if strings.Contains(oneLine(maskCommand(f.Command)), text) {
				f.Field, f.Command, f.Note = field, text, maskText(f.Note)
				out = append(out, f)
				return
			}
		}
	}
	for _, c := range r.commands() {
		if c.name != "stop" && c.name != "ready_check" {
			look(c.name, *c.text)
		}
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// fit keeps a revision within its bounds: the oldest items an analysis took
// out go first, then what an analysis added last. What a person wrote or
// took out stays.
func (c *Content) fit() {
	drop := func() bool {
		if i := slices.IndexFunc(c.Removed, func(x Removed) bool { return x.RemovedBy == ByAnalysis }); i >= 0 {
			c.Removed = slices.Delete(slices.Clone(c.Removed), i, i+1)
			return true
		}
		return false
	}
	for len(c.Removed) > MaxRemoved && drop() {
	}
	for i := range c.Items {
		c.Items[i].Missing = cut(c.Items[i].Missing)
	}
	for i := range c.Removed {
		c.Removed[i].Reason = cut(c.Removed[i].Reason)
	}
	for i := range c.Recipes {
		if c.Recipes[i].Change != nil {
			for j := range c.Recipes[i].Change.Failed {
				f := &c.Recipes[i].Change.Failed[j]
				f.Note = cut(f.Note)
			}
		}
	}
	for c.size() > MaxBytes {
		if drop() {
			continue
		}
		last := -1
		for i, x := range c.Items {
			if !x.Owned() {
				last = i
			}
		}
		if last < 0 {
			return
		}
		c.Items = slices.Delete(slices.Clone(c.Items), last, last+1)
	}
}

// maxReasonRunes bounds a reason an analysis gave.
const maxReasonRunes = 600

func cut(s string) string {
	if r := []rune(s); len(r) > maxReasonRunes {
		return string(r[:maxReasonRunes-3]) + "..."
	}
	return s
}
