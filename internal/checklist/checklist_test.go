package checklist

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func item(id, name, location string) Item {
	return Item{ID: id, Kind: "api", Name: name, HowToCheck: "넣으면 " + name, Location: location, Origin: ByAnalysis}
}

func ids(l []Item) string {
	var out []string
	for _, x := range l {
		out = append(out, x.ID)
	}
	return strings.Join(out, " ")
}

func removedIDs(l []Removed) string {
	var out []string
	for _, x := range l {
		out = append(out, x.ID+":"+x.RemovedBy)
	}
	return strings.Join(out, " ")
}

// TC-1724: the result of an analysis put on the saved list keeps the ids and
// their order, takes over new words and places, moves what is gone to the
// removed items and puts back what is found again. Nothing new gives the same
// revision.
func TestMergeTakesOverWhatTheAnalysisFound(t *testing.T) {
	base := Content{Items: []Item{item("create-order", "주문 만들기", "a.go:3"), item("export-xml", "XML 내보내기", "x.go:1"), item("list-orders", "주문 목록", "a.go:9")},
		Removed: []Removed{{Item: item("import-csv", "CSV 가져오기", "c.go:1"), Reason: "없어졌다", RemovedBy: ByAnalysis}}}
	first := Merge(nil, nil, Result{Items: base.Items})
	if ids(first.Items) != "create-order export-xml list-orders" || first.Items[0].Origin != ByAnalysis || first.Removed == nil {
		t.Fatalf("the first list %+v", first)
	}
	if got := Merge(&base, &base, Result{Items: base.Items}); !got.Same(base) {
		t.Errorf("nothing new changes the list: %+v", got)
	}
	got := Merge(&base, &base, Result{Items: []Item{item("list-orders", "주문 목록 보기", "b.go:2"), item("create-order", "주문 만들기", "a.go:5"), item("cancel-order", "주문 취소", "a.go:20"), item("import-csv", "CSV 가져오기", "d.go:4")},
		Removed: map[string]string{"export-xml": "코드가 없어졌다"}})
	if ids(got.Items) != "create-order list-orders cancel-order import-csv" || removedIDs(got.Removed) != "export-xml:analysis" {
		t.Fatalf("%s / %s", ids(got.Items), removedIDs(got.Removed))
	}
	if x := got.item("list-orders"); x.Name != "주문 목록 보기" || x.Location != "b.go:2" || got.item("create-order").Location != "a.go:5" || got.item("import-csv").Location != "d.go:4" {
		t.Errorf("new words and places are taken over: %+v", got.Items)
	}
	if r := got.Removed[0]; r.Name != "XML 내보내기" || r.Reason != "코드가 없어졌다" {
		t.Errorf("a removed item is kept as it was: %+v", r)
	}
	// An item the analysis said nothing of stays for the next one.
	if got := Merge(&base, &base, Result{Items: base.Items[:1]}); ids(got.Items) != ids(base.Items) {
		t.Errorf("%s", ids(got.Items))
	}
}

func TestMergeKeepsTheBounds(t *testing.T) {
	var many []Item
	for i := range MaxItems + 5 {
		many = append(many, item(fmt.Sprintf("item-%d", i), "항목", "a.go:1"))
	}
	if got := Merge(nil, nil, Result{Items: many}); len(got.Items) != MaxItems {
		t.Errorf("%d items", len(got.Items))
	}
	var gone []Removed
	for i := range MaxRemoved {
		gone = append(gone, Removed{Item: item(fmt.Sprintf("gone-%d", i), "항목", "a.go:1"), RemovedBy: ByAnalysis})
	}
	gone[0].RemovedBy = ByUser
	base := Content{Items: many[:2], Removed: gone}
	got := Merge(&base, &base, Result{Items: many[:1], Removed: map[string]string{"item-1": "없다"}})
	if len(got.Removed) != MaxRemoved || got.Removed[0].ID != "gone-0" || got.removed("gone-1") != nil || got.removed("item-1") == nil {
		t.Errorf("the oldest an analysis took out goes first: %d %s", len(got.Removed), removedIDs(got.Removed[:3]))
	}
	long := strings.Repeat("가", 5000)
	for i := range many {
		many[i].HowToCheck = long
	}
	many[0].Origin = ByUser
	base = Content{Items: many[:30]}
	if got := Merge(&base, &base, Result{Items: many[:120]}); got.size() > MaxBytes || got.item("item-0") == nil || len(got.Items) < 30 {
		t.Errorf("%d items in %d bytes", len(got.Items), got.size())
	}
}

// TC-1725: what a person wrote, changed, took out or put back stays as the
// person left it; an analysis finds only its place.
func TestMergeKeepsWhatAPersonDecided(t *testing.T) {
	own := item("refund", "환불", "")
	own.Origin = ByUser
	edited := item("create-order", "주문 두 번 누르기", "a.go:3")
	edited.Edited = true
	lost := item("login", "로그인", "l.go:1")
	lost.Edited = true
	base := Content{Items: []Item{own, edited, lost, item("list-orders", "주문 목록", "a.go:9")},
		Removed: []Removed{{Item: item("health", "상태 확인", "h.go:1"), Reason: "보지 않는다", RemovedBy: ByUser}}}
	r := Result{Items: []Item{item("refund", "환불 API", "r.go:7"), item("create-order", "주문 만들기", "a.go:30"), item("list-orders", "주문 목록", "a.go:9"), item("health", "상태 확인", "h.go:1")},
		Removed: map[string]string{"login": "로그인 화면이 없어졌다"}}
	got := Merge(&base, &base, r)
	if x := got.item("refund"); x.Name != "환불" || x.Location != "r.go:7" || x.Origin != ByUser {
		t.Errorf("an added item: %+v", x)
	}
	if x := got.item("create-order"); x.Name != "주문 두 번 누르기" || x.HowToCheck != edited.HowToCheck || x.Location != "a.go:30" || !x.Edited {
		t.Errorf("a changed item: %+v", x)
	}
	if x := got.item("login"); x == nil || x.Missing != "로그인 화면이 없어졌다" || got.removed("login") != nil {
		t.Errorf("a changed item that is gone: %+v", x)
	}
	if got.item("health") != nil || removedIDs(got.Removed) != "health:user" {
		t.Errorf("an item a person took out came back: %s", ids(got.Items))
	}
	// Found again, it is no longer missing.
	r = Result{Items: append(slices.Clone(r.Items), item("login", "로그인", "m.go:2"))}
	if x := Merge(&got, &got, r).item("login"); x.Missing != "" || x.Location != "m.go:2" {
		t.Errorf("%+v", x)
	}

	// What a person does while the analysis runs is on top of its result.
	newest := base.Whole()
	newest.Items[3].Name, newest.Items[3].Edited = "주문 목록과 쪽 넘기기", true
	newest.Items[1].Location = "a.go:4"
	newest.Items = append(newest.Items, Item{ID: "coupon", Kind: "api", Name: "쿠폰", HowToCheck: "x", Origin: ByUser})
	newest.Removed = append(newest.Removed, Removed{Item: newest.Items[0], RemovedBy: ByUser})
	newest.Items = newest.Items[1:]
	got = Merge(&base, &newest, r)
	if ids(got.Items) != "create-order login list-orders coupon" || got.item("list-orders").Name != "주문 목록과 쪽 넘기기" || got.item("create-order").Location != "a.go:4" || got.removed("refund") == nil {
		t.Errorf("%s %+v", ids(got.Items), got.Items)
	}
	// Without a list at the start a person's new list is kept and filled.
	got = Merge(nil, &Content{Items: []Item{own}}, Result{Items: []Item{item("list-orders", "주문 목록", "a.go:9")}})
	if ids(got.Items) != "refund list-orders" {
		t.Errorf("%s", ids(got.Items))
	}
}

func recipe(component, build, test string) Recipe {
	return Recipe{ComponentID: component, Build: build, Test: test, Settings: []string{}, Services: []string{}, Origin: ByAnalysis}
}

// TC-1726: each component keeps the recipe that worked last; one that
// changed says which command of the earlier one had failed and why. A
// person's recipe is replaced only when one of its commands failed.
func TestMergeKeepsTheRecipeThatWorkedLast(t *testing.T) {
	base := Content{Recipes: []Recipe{recipe("api", "go build ./cmd/api", "go test ./..."), recipe("web", "npm run build", "npm test"), recipe("old-tool", "make tool", "")}}
	if got := Merge(&base, &base, Result{Recipes: base.Recipes[:1], Components: []string{"api", "web", "old-tool"}}); !got.Same(base) {
		t.Errorf("a component without a new recipe keeps its own: %+v", got.Recipes)
	}
	code := 2
	r := Result{Recipes: []Recipe{recipe("api", "go build -o bin/api ./cmd/server", "go test ./..."), recipe("web", "npm run build", "npm test")}, Components: []string{"api", "web"},
		Failed: []FailedCommand{{Command: "cd /work &&  go build ./cmd/api", ExitCode: &code, Note: "cmd/api 폴더가 없다"}}}
	got := Merge(&base, &base, r)
	if len(got.Recipes) != 2 || got.recipe("old-tool") != nil {
		t.Fatalf("a component that is no part any more goes: %+v", got.Recipes)
	}
	x := got.recipe("api")
	if x.Build != "go build -o bin/api ./cmd/server" || x.Change == nil || !slices.Equal(x.Change.Fields, []string{"build"}) || len(x.Change.Failed) != 1 {
		t.Fatalf("%+v", x)
	}
	if f := x.Change.Failed[0]; f.Field != "build" || f.Command != "go build ./cmd/api" || *f.ExitCode != 2 || f.Note != "cmd/api 폴더가 없다" {
		t.Errorf("%+v", f)
	}
	// The reason stays as long as the recipe does.
	if again := Merge(&got, &got, Result{Recipes: r.Recipes}); !again.Same(got) {
		t.Errorf("%+v", again.Recipes)
	}

	mine := got.Whole()
	mine.Recipes[0] = recipe("api", "make api", "go test ./...")
	mine.Recipes[0].Origin = ByUser
	if kept := Merge(&mine, &mine, Result{Recipes: r.Recipes}); kept.recipe("api").Build != "make api" || kept.recipe("api").Origin != ByUser {
		t.Errorf("a person's recipe that did not fail stays: %+v", kept.recipe("api"))
	}
	failed := Result{Recipes: r.Recipes, Failed: []FailedCommand{{Command: "make api", ExitCode: &code, Note: "규칙이 없다"}}}
	if new := Merge(&mine, &mine, failed); new.recipe("api").Origin != ByAnalysis || new.recipe("api").Change.Failed[0].Command != "make api" {
		t.Errorf("%+v", new.recipe("api"))
	}
	// Written while the analysis ran, it was not tried.
	if kept := Merge(&got, &mine, failed); kept.recipe("api").Build != "make api" {
		t.Errorf("%+v", kept.recipe("api"))
	}
}

// TC-1727: a recipe holds the names of settings and no value: an analysis's
// is hidden, a person's refused, and a reference to a setting is neither.
func TestRecipesHoldNoSecretValue(t *testing.T) {
	word := "PASS" + "WORD"
	for in, want := range map[string]string{
		"DB_" + word + "=hunter22 ./run":                 "DB_" + word + "=[REDACTED] ./run",
		"API_TO" + `KEN="a b" go run .`:                  "API_TO" + `KEN="[REDACTED]" go run .`,
		"app --to" + "ken abcd1234 --port 80":            "app --to" + "ken [REDACTED] --port 80",
		"app --to" + "ken=abcd1234":                      "app --to" + "ken=[REDACTED]",
		"curl 'http://127.0.0.1/?access_to" + "ken=ab&x": "curl 'http://127.0.0.1/?access_to" + "ken=[REDACTED]&x",
		"psql postgres://me:pw12@127.0.0.1/app":          "psql postgres://me:[REDACTED]@127.0.0.1/app",
		"JWT_SEC" + "RET=$JWT_SEC" + "RET ./run":         "JWT_SEC" + "RET=$JWT_SEC" + "RET ./run",
		`APP_KEY_FILE=/run/key PORT=80 X="${Y}" ./run`:   `APP_KEY_FILE=/run/key PORT=80 X="${Y}" ./run`,
		word + `="${DB}" ./run --to` + "ken-file /x":     word + `="${DB}" ./run --to` + "ken-file /x",
		"npm run build -- --mode production":             "npm run build -- --mode production",
	} {
		got := maskCommand(in)
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
		if maskCommand(got) != got {
			t.Errorf("%q changes when it is masked again", got)
		}
	}
	x := recipe("api", "DB_"+word+"=hunter22 make", "")
	x.Settings, x.Services = []string{"DATABASE_URL=postgres://a:b@c/d", "PORT", "PORT: 80", " "}, []string{"DB: POSTGRES_" + word + "=hunter22 postgres -D x"}
	got := Merge(nil, nil, Result{Recipes: []Recipe{x}})
	b, _ := got.Encode()
	if s := string(b); strings.Contains(s, "hunter22") || strings.Contains(s, "a:b@") {
		t.Errorf("a value is stored: %s", s)
	}
	if !slices.Equal(got.Recipes[0].Settings, []string{"DATABASE_URL", "PORT"}) {
		t.Errorf("%q", got.Recipes[0].Settings)
	}
	_, faults := Edit{Recipes: []EditRecipe{{ComponentID: "api", Start: "DB_" + word + "=hunter22 ./run", Settings: []string{"PORT=80"}, Services: []string{"DB: psql postgres://me:pw12@h/a"}}}}.Apply(Content{})
	want := []Fault{{"recipes[0].start", FaultSecret}, {"recipes[0].services[0]", FaultSecret}, {"recipes[0].settings[0]", FaultSettingValue}}
	if !slices.Equal(faults, want) {
		t.Errorf("%+v", faults)
	}
	_, faults = Edit{Items: []EditItem{{Kind: "api", Name: "x", HowToCheck: "s" + "k-" + strings.Repeat("a1B2", 5)}}}.Apply(Content{})
	if !slices.Equal(faults, []Fault{{"items[0].how_to_check", FaultSecret}}) {
		t.Errorf("%+v", faults)
	}
}

func asEdit(c Content) Edit {
	var e Edit
	for _, x := range c.Items {
		e.Items = append(e.Items, EditItem{ID: x.ID, Kind: x.Kind, Name: x.Name, HowToCheck: x.HowToCheck, Location: &x.Location})
	}
	for _, x := range c.Removed {
		e.Removed = append(e.Removed, EditRemoved{ID: x.ID, Reason: x.Reason})
	}
	for _, x := range c.Recipes {
		e.Recipes = append(e.Recipes, EditRecipe{ComponentID: x.ComponentID, Install: x.Install, Build: x.Build, Test: x.Test, Start: x.Start, ReadyCheck: x.ReadyCheck, Stop: x.Stop, Settings: x.Settings, Services: x.Services})
	}
	return e
}

// TC-1728: an edit is the whole list. Sent back as it was read it changes
// nothing, whatever an analysis stored; what a person changed, added, took
// out and put back is marked as theirs; an item that is simply not there is
// refused.
func TestEditIsTheWholeList(t *testing.T) {
	word := "PASS" + "WORD"
	x := recipe("api", "DB_"+word+"=hunter22 make", "")
	x.Settings = []string{"PORT=80"}
	lost := item("login", "로그인", "l.go:1")
	lost.Edited = true
	saved := Merge(&Content{Items: []Item{lost}}, &Content{Items: []Item{lost, {ID: "own", Kind: "feature", Name: "내 것", HowToCheck: "x", Origin: ByUser}}},
		Result{Items: []Item{item("create-order", "POST /orders 주문 만들기", "a.go:3")}, Removed: map[string]string{"login": strings.Repeat("없다", 1000)}, Recipes: []Recipe{x}})
	saved.Removed = append(saved.Removed, Removed{Item: item("old", "옛것", "o.go:1"), Reason: "없다", RemovedBy: ByAnalysis}, Removed{Item: item("health", "상태", "h.go:1"), RemovedBy: ByUser})
	got, faults := asEdit(saved).Apply(saved)
	if faults != nil || !got.Same(saved) {
		t.Fatalf("sent back as it was: %v\n%+v\n%+v", faults, got, saved)
	}

	e := asEdit(saved)
	e.Items[2].HowToCheck = "두 번 눌러도 하나만 생긴다"
	e.Items = append(e.Items[1:], EditItem{ID: "old", Kind: "api", Name: "옛것", HowToCheck: "넣으면 옛것"}, EditItem{Kind: "api", Name: "POST /orders 환불"}, EditItem{Kind: "risky_code", Name: "날짜 계산", HowToCheck: "월말"}, EditItem{Kind: "api", Name: "create order", HowToCheck: "x"})
	e.Items[3].HowToCheck = "환불하면 재고가 돌아온다"
	e.Removed = []EditRemoved{{ID: "login", Reason: "로그인은 보지 않는다"}, {ID: "health"}}
	e.Recipes[0].Build = "make api"
	got, faults = e.Apply(saved)
	if faults != nil {
		t.Fatal(faults)
	}
	if ids(got.Items) != "own create-order old post-orders risky-code-added create-order-2" || removedIDs(got.Removed) != "login:user health:user" {
		t.Fatalf("%s / %s", ids(got.Items), removedIDs(got.Removed))
	}
	if x := got.item("create-order"); !x.Edited || x.Origin != ByAnalysis || x.Location != "a.go:3" {
		t.Errorf("%+v", x)
	}
	if x := got.item("old"); !x.Edited || x.Location != "o.go:1" {
		t.Errorf("a restored item is a person's from then on: %+v", x)
	}
	if x := got.item("post-orders"); x.Origin != ByUser || x.Location != "" || got.item("own").Edited {
		t.Errorf("%+v", x)
	}
	if got.Removed[0].Reason != "로그인은 보지 않는다" || got.Recipes[0].Origin != ByUser || got.Recipes[0].Change != nil {
		t.Errorf("%+v %+v", got.Removed[0], got.Recipes[0])
	}

	location := "a.go"
	bad := Edit{Items: []EditItem{{ID: "create-order", Kind: "page", Name: " ", HowToCheck: "x", Location: &location}, {ID: "create-order"}, {ID: "Bad ID", Kind: "api", Name: "x", HowToCheck: "x"}},
		Removed: []EditRemoved{{ID: "nobody"}, {ID: "own"}, {ID: "own"}}, Recipes: []EditRecipe{{ComponentID: "api"}, {ComponentID: "api"}}}
	_, faults = bad.Apply(saved)
	want := []Fault{{"items[0].location", FaultInvalid}, {"items[0].kind", FaultInvalid}, {"items[0].name", FaultRequired}, {"items[1].id", FaultTwice}, {"items[2].id", FaultInvalid},
		{"removed[0].id", FaultUnknown}, {"removed[2].id", FaultTwice}, {"login", FaultLeftOut}, {"old", FaultLeftOut}, {"health", FaultLeftOut}, {"recipes[0]", FaultRequired}, {"recipes[1].component_id", FaultTwice}}
	if !slices.Equal(faults, want) {
		t.Errorf("%+v", faults)
	}
	if _, faults = (Edit{Items: make([]EditItem, MaxItems+1)}).Apply(Content{}); !slices.Equal(faults, []Fault{{"items", FaultTooMany}}) {
		t.Errorf("%+v", faults)
	}
}

// TC-1731: the files that differ between two sources, by their names and
// contents; what is past the bound is counted.
func TestCompareListsTheChangedFiles(t *testing.T) {
	got, more := Compare(map[string]string{"a": "1", "b": "1", "c": "1"}, map[string]string{"a": "1", "b": "2", "d": "1"})
	if more != 0 || !slices.Equal(got, []FileChange{{"b", FileChanged}, {"c", FileRemoved}, {"d", FileAdded}}) {
		t.Errorf("%+v %d", got, more)
	}
	if got, more = Compare(map[string]string{"a": "1"}, map[string]string{"a": "1"}); got == nil || len(got) != 0 || more != 0 {
		t.Errorf("%+v %d", got, more)
	}
	many := map[string]string{}
	for i := range maxChanges + 7 {
		many[fmt.Sprintf("f%05d", i)] = "1"
	}
	if got, more = Compare(nil, many); len(got) != maxChanges || more != 7 {
		t.Errorf("%d %d", len(got), more)
	}
}
