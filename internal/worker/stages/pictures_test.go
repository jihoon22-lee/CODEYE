package stages

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/skipbasis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// show uses one item in the browser, takes a picture and records it.
func show(c *chat, id string) string {
	c.model.t.Helper()
	text := c.use("browser", object{"action": "screenshot", "name": "see-" + id})
	number, _, _ := strings.Cut(strings.TrimLeft(text, "[ "), " ")
	c.record("checks", object{"id": "use-" + id, "checklist_id": id, "result": "pass", "action": "연다", "expected": "보인다", "actual": "보였다", "evidence": []string{strings.Trim(number, "]:,.")}, "screenshot": "see-" + id})
	return text
}

// ends is how each conversation of a stage ended.
func (r *rig) ends(stage string) (out []string) {
	for _, c := range r.docs[stage].Conversations {
		out = append(out, c.Ended)
	}
	return out
}

func (r *rig) pictures() (out []int) {
	for _, c := range r.model.chats {
		out = append(out, c.pictures)
	}
	return out
}

// TC-1826: a conversation is shown eight pictures, whatever messages it was
// sent. The screens after them are saved and recorded like the others, and
// the answer holds the saved name and the page's text. A server that takes
// eight in one request never refuses.
func TestConversationIsShownEightPictures(t *testing.T) {
	var last []string
	r := newRig(t, testBase(), Limits{}, func(c *chat) opencode.Reply {
		share := c.share()
		if c.n == 1 && len(c.texts) == 1 {
			if text := c.says("browser"); !strings.Contains(text, "the first 8 screenshots") {
				t.Errorf("the browser is offered as %q", text)
			}
			for _, id := range share[:5] {
				show(c, id)
			}
			return opencode.Reply{Text: "잠깐 멈춘다"}
		}
		if c.n == 1 {
			share = share[5:]
		}
		for _, id := range share {
			last = append(last, show(c, id))
		}
		return c.finish("done", "", "")
	})
	r.model.takes = 8
	r.given("checklist", "done", "", "", map[string][]object{"items": items(12)})
	r.run(stageTask("app"))
	if p := r.parts["app"]; p.Status != "done" || len(p.Lists["checks"]) != 12 {
		t.Errorf("%+v", p)
	}
	if got := r.pictures(); !slices.Equal(got, []int{8, 2}) || !slices.Equal(r.ends("app"), []string{"", ""}) {
		t.Fatalf("pictures shown %v, conversations ended %q", got, r.ends("app"))
	}
	saved := 0
	for _, c := range r.docs["app"].Commands {
		if c.Screen != nil {
			saved++
		}
	}
	if saved != 12 {
		t.Errorf("%d screens saved", saved)
	}
	for i, want := range map[int]string{0: "그림을 2개 더", 2: "마지막 그림", 3: "그림 8개를 다", 4: "그림 8개를 다", 5: "그림을 7개 더"} {
		if !strings.Contains(last[i], want) || !strings.Contains(last[i], "the page") || !strings.Contains(last[i], fmt.Sprintf("saved see-item-%c.png", 'f'+i)) {
			t.Errorf("screenshot %d, nothing of %q: %s", i, want, last[i])
		}
	}
}

// TC-1827: where the model's server takes fewer pictures, the conversation
// it cut hands the rest of its share to one without pictures. Once that is
// answered no later conversation of the analysis is shown any.
func TestServerThatTakesFewerPictures(t *testing.T) {
	r := newRig(t, testBase(), Limits{Hold: time.Minute}, func(c *chat) opencode.Reply {
		if text := c.says("browser"); strings.Contains(text, "not the picture") != (c.n > 1) {
			t.Errorf("conversation %d: the browser is offered as %q", c.n, text)
		}
		if c.stage == "recheck" {
			c.use("browser", object{"action": "screenshot", "name": "again"})
			c.record("verdicts", object{"problem_id": c.share()[0], "verdict": "unconfirmed", "occurs": "usual", "reason": "모른다"})
			return c.finish("done", "", "")
		}
		if c.n == 2 && !strings.Contains(c.texts[0], `"id":"use-item-b"`) {
			t.Error("not told what the conversation before recorded")
		}
		for _, id := range c.share() {
			show(c, id)
		}
		return c.finish("done", "", "")
	})
	r.model.takes = 2
	all := items(12)
	all[1]["kind"], all[4]["kind"] = "risky_code", "risky_code"
	r.given("checklist", "done", "", "", map[string][]object{"items": all})
	r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-high", "error", "high", object{"locations": []string{"app/main.py:4"}})}})
	begun := time.Now()
	r.run(stageTask("app"))
	r.run(stageTask("recheck"))
	if took := time.Since(begun); took > 30*time.Second {
		t.Errorf("a refused request was waited for: %s", took)
	}
	if p := r.parts["app"]; p.Status != "done" || p.Reason != "" || len(p.Lists["checks"]) != 12 {
		t.Errorf("%+v", p)
	}
	if got := r.pictures(); !slices.Equal(got, []int{3, 0, 0}) {
		t.Errorf("pictures shown %v", got)
	}
	if got := r.ends("app"); !slices.Equal(got, []string{"model_request_refused", ""}) {
		t.Errorf("ended %q", got)
	}
	if d := r.docs["app"].Conversations; len(d) == 2 && (len(d[0].Share) != 12 || len(d[1].Share) != 10 || d[1].Share[0] != "item-c" || d[1].Share[2] != "item-e") {
		t.Errorf("shares %v and %v", d[0].Share, d[1].Share)
	}
}

// TC-1828: a conversation that goes on without pictures and is cut as well
// ends its share with the provider's reason. A refused request is asked once
// more at once and never waited for; a server that is away is waited for
// once for both conversations, which count as one failure. The two together
// keep to the time of one, and a share with nothing left gets no second one.
func TestConversationWithoutPicturesIsCutToo(t *testing.T) {
	const refused, silent = "모델 서버가 요청을 받지 않았다", "모델이 답하지 않았다"
	for name, c := range map[string]struct {
		status int
		limits Limits
		items  int
		// done is how many items the first conversation of a share records,
		// took how long it works.
		done int
		took time.Duration
		// messages are those of each conversation, holds how often one waited.
		messages []int
		holds    int
		ends     string
		why      string
	}{
		"refused":        {status: 400, limits: Limits{Hold: time.Hour}, items: 2, done: 1, messages: []int{2, 1}, ends: "partial", why: refused},
		"too large":      {status: 413, limits: Limits{Hold: time.Hour}, items: 2, messages: []int{2, 1}, ends: "not_done", why: refused},
		"away":           {status: 503, limits: Limits{Hold: 200 * time.Millisecond}, items: 2, done: 1, messages: []int{2, 1}, holds: 1, ends: "partial", why: silent},
		"rate limit":     {status: 429, limits: Limits{Hold: 200 * time.Millisecond}, items: 2, done: 1, messages: []int{2}, holds: 1, ends: "partial", why: "사용량 제한"},
		"no time left":   {status: 400, limits: Limits{Hold: time.Hour, Conversation: shortestMessage + 200*time.Millisecond}, items: 2, done: 1, took: 300 * time.Millisecond, messages: []int{2}, ends: "partial", why: refused},
		"nothing left":   {status: 400, limits: Limits{Hold: time.Hour}, items: 2, done: 2, messages: []int{2}, ends: "done"},
		"three in a row": {status: 400, limits: Limits{Hold: time.Hour}, items: 40, messages: []int{2, 1, 2, 1, 2, 1}, ends: "not_done", why: refused},
	} {
		reply := opencode.Reply{Reason: "model_unavailable", Provider: &opencode.ProviderFailure{Status: c.status}}
		if c.status == 429 {
			reply.Reason = "model_rate_limited"
		}
		r := newRig(t, testBase(), c.limits, func(x *chat) opencode.Reply {
			r := reply
			if x.n%2 == 1 && len(x.texts) == 1 {
				for _, id := range x.share()[:c.done] {
					show(x, id)
				}
				x.use("browser", object{"action": "screenshot", "name": "more"})
				time.Sleep(c.took)
				r.StepDone = true
			}
			return r
		})
		r.given("checklist", "done", "", "", map[string][]object{"items": items(c.items)})
		begun := time.Now()
		r.run(stageTask("app"))
		took := time.Since(begun)
		var messages []int
		for _, x := range r.model.chats {
			messages = append(messages, len(x.texts))
		}
		p := r.parts["app"]
		if !slices.Equal(messages, c.messages) || p.Status != c.ends || !strings.Contains(p.Reason, c.why) || len(p.Lists["checks"]) != c.done {
			t.Errorf("%s: messages %v, %s %q, %d checks", name, messages, p.Status, p.Reason, len(p.Lists["checks"]))
		}
		if hold := time.Duration(c.holds) * c.limits.Hold; took < hold || took > hold+c.took+20*time.Second {
			t.Errorf("%s: took %s", name, took)
		}
	}
}

// TC-1825: a stage that used the browser without pictures, after the model's
// server failed a conversation that saw some, says so with the code of that
// failure. Only a server that refused the request leaves the later
// conversations without pictures too, and only then the same inputs are
// expected to end the same way. A stage without the browser says nothing.
func TestStagesSayTheyWereHeldWithoutPictures(t *testing.T) {
	const refused, away = "stage_held_without_pictures:model_request_refused", "stage_held_without_pictures:model_unavailable"
	for _, c := range []struct {
		name   string
		status int
		// blind: the rest of the share that was cut off is done without the
		// browser.
		blind bool
		// pictures are those of the two conversations for the first share, the
		// one for the second and the ones of the two later stages.
		pictures     []int
		app, recheck []string
		stands       bool
	}{
		{name: "refused", status: 400, pictures: []int{1, 0, 0, 0, 0}, app: []string{refused}, recheck: []string{refused}, stands: true},
		{name: "refused, the rest without the browser", status: 413, blind: true, pictures: []int{1, 0, 0, 0, 0}, app: []string{refused}, recheck: []string{refused}, stands: true},
		{name: "away", status: 503, pictures: []int{1, 0, 2, 0, 1}, app: []string{away}},
		{name: "away, the rest without the browser", status: 503, blind: true, pictures: []int{1, 0, 2, 0, 1}, stands: true},
	} {
		r := newRig(t, testBase(), Limits{}, func(x *chat) opencode.Reply {
			switch {
			case x.stage == "load":
				x.use("load", object{"url": "http://127.0.0.1:8000/orders", "concurrency": 1, "seconds": 5})
				return x.finish("partial", "모른다", "")
			case x.stage == "recheck":
				x.use("browser", object{"action": "screenshot", "name": "again"})
				x.record("verdicts", object{"problem_id": x.share()[0], "verdict": "unconfirmed", "occurs": "usual", "reason": "모른다"})
				return x.finish("done", "", "")
			case x.n == 1:
				if len(x.texts) == 1 {
					show(x, x.share()[0])
				}
				return opencode.Reply{Reason: "model_unavailable", StepDone: true, Provider: &opencode.ProviderFailure{Status: c.status}}
			}
			for _, id := range x.share() {
				if x.n == 2 && c.blind {
					x.record("checks", object{"id": "use-" + id, "checklist_id": id, "result": "not_tried", "note": "해 보지 못했다"})
				} else {
					show(x, id)
				}
			}
			return x.finish("done", "", "")
		})
		r.model.lenient = true
		r.given("checklist", "done", "", "", map[string][]object{"items": items(12)})
		r.given("code_review", "done", "", "", map[string][]object{"problems": {problem("p-high", "error", "high", object{"locations": []string{"app/main.py:4"}})}})
		for _, stage := range []string{"app", "load", "recheck"} {
			r.run(stageTask(stage))
		}
		if got := r.pictures(); !slices.Equal(got, c.pictures) {
			t.Errorf("%s: pictures shown %v, want %v", c.name, got, c.pictures)
		}
		// This job has no secrets analysis, which every stage says.
		others := func(l []string) []string {
			return slices.DeleteFunc(slices.Clone(l), func(code string) bool { return code == LimNotScreened })
		}
		var said []string
		for stage, want := range map[string][]string{"app": c.app, "load": nil, "recheck": c.recheck} {
			got := others(r.docs[stage].Limitations)
			if !slices.Equal(got, want) || !slices.Equal(others(r.result[stage].Limitations), want) {
				t.Errorf("%s: %s says %v, want %v", c.name, stage, got, want)
			}
			said = append(said, got...)
		}
		if ok, why := skipbasis.Report("completed", []byte(mustJSON(t, object{"status": "completed", "limitations": said}))); ok != c.stands {
			t.Errorf("%s: a basis %v (%s) with %v", c.name, ok, why, said)
		}
	}
}
