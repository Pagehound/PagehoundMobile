package mobile

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

func listedJobs(raw string, rows *[]activity) bool {
	var v activityView
	if json.Unmarshal([]byte(raw), &v) != nil {
		return false
	}
	*rows = nil
	for _, e := range v.Entries {
		*rows = append(*rows, e.Jobs...)
	}
	return true
}

// Audiobooks a to h, two of them already drawn. a is paired with e.
func statusClient(t *testing.T, reply func(path, body string) (*Reply, error)) *Client {
	t.Helper()
	c, _ := accessShelf(t, func(path, body, _, _, _ string) (*Reply, error) { return reply(path, body) })
	for _, id := range []string{"b", "c", "d", "f", "g", "h"} {
		b := *c.shelf.find("a")
		b.ID, b.Generation, b.Pair, b.Title, b.Waveform = id, "gen-"+id, "", "Book "+id, ""
		if id == "g" || id == "h" {
			b.Waveform = "/v1/waveforms/" + id
		}
		c.shelf.byID[id] = len(c.shelf.Items)
		c.shelf.Items = append(c.shelf.Items, b)
	}
	c.shelf.Analyze = true
	return c
}

func viewOf(t *testing.T, c *Client) activityView {
	t.Helper()
	raw, err := c.Activity("", "")
	var v activityView
	if err != nil || json.Unmarshal([]byte(raw), &v) != nil {
		t.Fatal(raw, err)
	}
	return v
}

func entries(v activityView) string {
	var out []string
	for _, e := range v.Entries {
		s := e.Key
		if w := e.Wave; w != nil {
			s += "=" + w.Label
			if w.First {
				s += "!"
			}
			if w.Retry {
				s += "?"
			}
		}
		for _, j := range e.Jobs {
			s += "+" + j.Kind
		}
		if f := e.Failures; f != nil {
			s += "[" + strings.Join(f.Items, ",") + "]"
			if f.Retry {
				s += "?"
			}
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

const statusJobs = `"jobs":[{"id":"1","item":"a","kind":"m4b","state":"complete"},{"id":"2","item":"g","kind":"mp3","state":"complete"},{"id":"3","item":"a","ebook":"e","kind":"align","state":"failed"}]`

func TestActivityGroupsAndOrders(t *testing.T) {
	for _, test := range []struct{ name, waves, want string }{
		{"ordinary", `"ready":2,"total":7,"waiting":5,"current":null`, "a=Waiting to start+m4b+align g=Waveform ready+mp3"},
		{"news first", `"ready":2,"total":7,"waiting":4,"current":"c","retrying":["d"],"failed":[{"item":"b","retryAt":0}]`,
			"c=Drawing now! b=Needs attention!? d=Waiting to start! a=Waiting to start+m4b+align g=Waveform ready+mp3"},
		{"news about a listed book", `"ready":2,"total":7,"waiting":5,"current":"a"`, "a=Drawing now!+m4b+align g=Waveform ready+mp3"},
		{"unavailable", `"ready":2,"total":5,"waiting":3,"current":null,"unavailable":["a","b"]`, "a=Not available+m4b+align g=Waveform ready+mp3"},
		{"shared failures", `"ready":2,"total":7,"waiting":1,"current":"f","failed":[{"item":"a"},{"item":"b"},{"item":"c"},{"item":"d"}]`,
			"f=Drawing now! failures[b,c,d]? a=Needs attention+m4b+align g=Waveform ready+mp3"},
		{"shared without current", `"ready":2,"total":7,"waiting":1,"current":null,"retrying":["f"],"failed":[{"item":"b"},{"item":"c"},{"item":"d"},{"item":"new"}]`,
			"failures[b,c,d]? f=Waiting to start! a=Waiting to start+m4b+align g=Waveform ready+mp3"},
		{"many retrying", `"ready":2,"total":7,"waiting":5,"current":null,"retrying":["a","b","c","d","d"]`, "a=Waiting to start+m4b+align g=Waveform ready+mp3"},
		{"unknown and ebook IDs", `"ready":2,"total":7,"waiting":4,"current":"new","retrying":["e","gone"],"failed":[{"item":"absent"}]`, "a=Waiting to start+m4b+align g=Waveform ready+mp3"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := statusClient(t, func(path, _ string) (*Reply, error) {
				if path != "activity" {
					t.Fatal("extra request", path)
				}
				return ok(`{` + statusJobs + `,"waveforms":{` + test.waves + `}}`)
			})
			first, err := c.Activity("", "")
			second, _ := c.Activity("", "")
			if v := viewOf(t, c); err != nil || entries(v) != test.want || v.Empty != "" || first != second {
				t.Fatalf("%s\n%s", entries(v), test.want)
			}
			// A reader without the permission sees why, but no button.
			c.shelf.Analyze = false
			if got := entries(viewOf(t, c)); got != strings.ReplaceAll(test.want, "?", "") {
				t.Fatal(got)
			}
		})
	}
}

func TestWaveformSummary(t *testing.T) {
	for _, test := range []struct {
		waves, ready, detail string
		meter                float64
	}{
		{`"ready":13,"total":47,"waiting":33,"secondsLeft":1140,"failed":[{"item":"x"}]`, "13 of 47 ready", "33 left to draw, about 19 min · 1 needs attention", 13. / 47},
		{`"ready":0,"total":2,"waiting":1,"secondsLeft":59,"failed":[{"item":"x"},{"item":"x"}]`, "0 of 2 ready", "1 left to draw, less than a minute · 1 needs attention", 0},
		{`"ready":1,"total":3,"waiting":2,"secondsLeft":5400`, "1 of 3 ready", "2 left to draw, about 1 hr 30 min", 1. / 3},
		{`"ready":1,"total":3,"waiting":2,"secondsLeft":null`, "1 of 3 ready", "2 left to draw", 1. / 3},
		{`"ready":1,"total":5,"waiting":2,"resting":true,"failed":[{"item":"x"},{"item":"y"}]`, "1 of 5 ready", "2 left to draw during the analysis hours set in Administration · 2 need attention", .2},
		{`"ready":1,"total":2,"waiting":0,"failed":[{"item":"x"}]`, "1 of 2 ready", "1 needs attention", -1},
		{`"ready":47,"total":47,"waiting":0`, "All 47 ready", "", -1},
		{`"ready":0,"total":0,"waiting":0`, "", "", 0},
		{`"ready":-1,"total":4,"waiting":5`, "", "", 0},
		{`"ready":1,"total":9,"waiting":5`, "", "", 0},
	} {
		var w waveStatus
		if err := json.Unmarshal([]byte("{"+test.waves+"}"), &w); err != nil {
			t.Fatal(err)
		}
		w.normalize()
		s := w.summary()
		if test.ready == "" {
			if s != nil {
				t.Fatal(test.waves, s)
			}
			continue
		}
		if s == nil || s.Ready != test.ready || s.Detail != test.detail || math.Abs(s.Meter-test.meter) > 1e-9 {
			t.Fatalf("%s: %+v", test.waves, s)
		}
	}
	now := time.UnixMilli(1e12)
	for left, want := range map[time.Duration]string{-time.Hour: "within the hour", 59 * time.Minute: "within the hour", 80 * time.Minute: "in about an hour",
		95 * time.Minute: "in about 2 hours", 24 * time.Hour: "in about 24 hours"} {
		if got := retryText(now.Add(left).UnixMilli(), now); got != want {
			t.Fatal(left, got)
		}
	}
}

func TestActivityRefreshAndEmptyText(t *testing.T) {
	for _, test := range []struct {
		reply, empty string
		every        int
	}{
		{`{"jobs":[]}`, "No jobs yet.", 12},
		{`{"jobs":[],"waveforms":{"ready":2,"total":2,"waiting":0}}`, "Nothing else is running.", 0},
		{`{"jobs":[],"waveforms":{"ready":0,"total":0,"waiting":0}}`, "No jobs yet.", 0},
		{`{"jobs":[],"waveforms":{"ready":5,"total":2,"waiting":0}}`, "No jobs yet.", 0},
		{`{"jobs":[],"waveforms":{"ready":2,"total":7,"waiting":5}}`, "", 10},
		{`{"jobs":[],"waveforms":{"ready":2,"total":7,"waiting":5,"resting":true}}`, "", 0},
		{`{"jobs":[],"waveforms":{"ready":2,"total":7,"waiting":5,"resting":true,"current":"new"}}`, "", 10},
		{`{"jobs":[{"id":"1","item":"g","kind":"m4b","state":"running"}],"waveforms":{"ready":2,"total":7,"waiting":5,"resting":true}}`, "", 10},
		{`{"jobs":[{"id":"1","item":"g","kind":"m4b","state":"complete"}],"waveforms":{"ready":2,"total":7,"waiting":5,"resting":true}}`, "", 0},
	} {
		c := statusClient(t, func(path, _ string) (*Reply, error) {
			if path == "activity" {
				return ok(test.reply)
			}
			return accessPage(nil, "")
		})
		c.shelf.Analyze = false
		if v := viewOf(t, c); v.Empty != test.empty || v.Every != test.every {
			t.Fatalf("%s: %q %d", test.reply, v.Empty, v.Every)
		}
	}
}

// Without the block, keep one row for each job in the server's order.
func TestActivityOnOlderServer(t *testing.T) {
	c := statusClient(t, func(string, string) (*Reply, error) { return ok(`{` + statusJobs + `}`) })
	v := viewOf(t, c)
	if got := entries(v); got != "1+m4b 2+mp3 3+align" || v.Summary != nil {
		t.Fatal(got)
	}
	raw, err := c.WaveformNote("a", "genA", "", "a")
	if err != nil || raw != encode(waveNote{}) {
		t.Fatal(raw, err)
	}
}

func noteOf(t *testing.T, c *Client) waveNote {
	t.Helper()
	raw, err := c.WaveformNote("a", "genA", "", "a")
	var n waveNote
	if err != nil || json.Unmarshal([]byte(raw), &n) != nil || n.Paths != c.WavePaths() {
		t.Fatal(raw, err)
	}
	n.Paths = 0
	return n
}

func TestWaveformNote(t *testing.T) {
	for _, test := range []struct {
		waves string
		want  waveNote
	}{
		{`"ready":2,"total":7,"waiting":5,"current":"a"`, waveNote{Text: "Drawing this book’s waveform now.", Link: true, Poll: true}},
		{`"ready":2,"total":7,"waiting":5,"current":"b"`, waveNote{Text: "Waveform waiting its turn.", Link: true, Poll: true}},
		{`"ready":2,"total":7,"waiting":5,"resting":true,"current":"b"`, waveNote{Text: "Waveform waiting for your server’s analysis hours.", Link: true, Poll: true}},
		{`"ready":2,"total":7,"waiting":5,"resting":true`, waveNote{Text: "Waveform waiting for your server’s analysis hours.", Link: true}},
		{`"ready":2,"total":7,"waiting":4,"failed":[{"item":"a","retryAt":5}]`, waveNote{Text: "Couldn’t draw this book’s waveform.", Link: true}},
		{`"ready":2,"total":6,"waiting":4,"unavailable":["a"]`, waveNote{Text: "This recording is too long for a waveform."}},
	} {
		c := statusClient(t, func(path, _ string) (*Reply, error) {
			if path != "activity" {
				t.Fatal("a matching shelf needs no other request", path)
			}
			return ok(`{"jobs":[],"waveforms":{` + test.waves + `}}`)
		})
		if n := noteOf(t, c); n != test.want {
			t.Fatalf("%s: %+v", test.waves, n)
		}
		c.shelf.find("a").Waveform = "/v1/waveforms/a"
		if n := noteOf(t, c); n != (waveNote{Ready: true}) {
			t.Fatal(n)
		}
		if raw, err := c.WaveformNote("a", "old", "", "a"); err != nil || raw != encode(waveNote{}) {
			t.Fatal("answered for a replaced recording", raw)
		}
	}
	c := statusClient(t, func(string, string) (*Reply, error) { return nil, offline })
	if _, err := c.WaveformNote("a", "genA", "", "a"); err != offline || c.NeedsReload() {
		t.Fatal(err)
	}
}

// Several books finish overnight. The reply is ahead of the shelf.
func TestActivityCatchesUp(t *testing.T) {
	waves := `"ready":4,"total":7,"waiting":3,"resting":true`
	var deltas int
	var next []edition
	fail := true
	c := statusClient(t, func(path, _ string) (*Reply, error) {
		switch {
		case path == "activity":
			return ok(`{` + statusJobs + `,"waveforms":{` + waves + `}}`)
		case strings.HasPrefix(path, "catalog?since="):
			deltas++
			if fail {
				return nil, offline
			}
			return accessPage(next, "")
		}
		t.Fatal(path)
		return nil, invalid
	})
	c.shelf.Analyze = false
	a := c.shelf.find("a")
	a.Timeline, a.Place.Seconds = 9, 12
	for _, id := range []string{"a", "b"} {
		b := *c.shelf.find(id)
		b.Waveform, b.Place.Seconds = "/v1/waveforms/"+id, 40
		next = append(next, b)
	}
	c.waves.miss("a", "genA", always, 0)
	if got := entries(viewOf(t, c)); got != "a+m4b+align g=Waveform ready+mp3" || deltas != 1 {
		t.Fatal("guessed", got, deltas)
	}
	if n := noteOf(t, c); n != (waveNote{}) {
		t.Fatal("polls while resting", n)
	}
	fail = false
	before := c.WavePaths()
	if n := noteOf(t, c); n != (waveNote{Ready: true}) || c.WavePaths() != before+2 {
		t.Fatal(n)
	}
	if got := entries(viewOf(t, c)); got != "a=Waveform ready+m4b+align g=Waveform ready+mp3" || deltas != 3 {
		t.Fatal(got, deltas)
	}
	if a = c.shelf.find("a"); a.Timeline != 9 || a.Place.Seconds != 12 {
		t.Fatal("moved the player")
	}
	if _, live, _ := c.waves.get("a", "genA"); live {
		t.Fatal("still held back by the old failure")
	}
	// A new book is ready but isn't on this shelf. One check settles it.
	waves = `"ready":5,"total":8,"waiting":3,"resting":true`
	c.shelf.find("a").Waveform = ""
	next = nil
	for range 3 {
		if n := noteOf(t, c); n.Text != "Waveform waiting for your server’s analysis hours." || n.Poll {
			t.Fatal(n)
		}
	}
	if deltas != 4 {
		t.Fatal("repeated the check", deltas)
	}
	// The last one finishes at the same count.
	waves = `"ready":5,"total":5,"waiting":0`
	viewOf(t, c)
	if viewOf(t, c); deltas != 5 {
		t.Fatal(deltas)
	}
}

func TestCatchUpKeepsAccessRules(t *testing.T) {
	var c *Client
	super := true
	c = statusClient(t, func(path, _ string) (*Reply, error) {
		if path == "activity" {
			return ok(`{"jobs":[],"waveforms":{"ready":3,"total":7,"waiting":4}}`)
		}
		b := *c.shelf.find("a")
		b.Waveform = "/v1/waveforms/a"
		if super {
			super = false
			c.mu.Lock()
			c.shelf.checked = "other"
			c.mu.Unlock()
			return accessPage(nil, "")
		}
		b.AudienceRevision++
		return accessPage([]edition{b}, "")
	})
	c.shelf.Analyze = false
	if _, err := c.WaveformNote("a", "genA", "", "a"); err != denied || !c.AccessChanged() || c.shelf.find("a").Waveform != "" {
		t.Fatal("installed a path past a changed audience", err)
	}
	if _, err := c.Activity("", "a"); err != denied {
		t.Fatal(err)
	}
}

func TestRetryWaveforms(t *testing.T) {
	code := 200
	var sent []string
	c := statusClient(t, func(path, body string) (*Reply, error) {
		if path != "manage" {
			t.Fatal(path)
		}
		sent = append(sent, body)
		if code == 0 {
			return nil, offline
		}
		return &Reply{Code: code, Data: []byte(`{}`)}, nil
	})
	// A slow answer must not hold up the listening place.
	c.writes.Lock()
	if c.RetryWaveforms("a") != nil || c.RetryWaveforms("") != nil {
		t.Fatal("retry")
	}
	c.writes.Unlock()
	if !slices.Equal(sent, []string{`{"action":"retry-waveforms","area":"activity","values":{"item":"a"}}`, `{"action":"retry-waveforms","area":"activity","values":{}}`}) {
		t.Fatal(sent)
	}
	if c.RetryWaveforms("e") != missing || c.RetryWaveforms("gone") != missing || len(sent) != 2 {
		t.Fatal("sent for a book that has no waveform")
	}
	for _, code = range []int{0, 404, 409} {
		if c.RetryWaveforms("a") == nil || c.NeedsReload() || c.AccessChanged() {
			t.Fatal(code)
		}
	}
	c.shelf.Analyze = false
	if c.RetryWaveforms("a") != denied || len(sent) != 5 {
		t.Fatal(fmt.Sprint("permission ", len(sent)))
	}
}

// A slow list from before the retry must not bring the old failure back,
// in Activity or under the player.
func TestOldActivityAfterRetry(t *testing.T) {
	for _, order := range []string{"list ends first", "retry ends first", "asked during the retry"} {
		for _, player := range []bool{false, true} {
			t.Run(fmt.Sprint(order, player), func(t *testing.T) {
				waves := `"ready":2,"total":7,"waiting":4,"failed":[{"item":"a"}]`
				started, list, retry := make(chan string, 2), make(chan bool), make(chan bool)
				slow := true
				c := statusClient(t, func(path, _ string) (*Reply, error) {
					reply := `{` + statusJobs + `,"waveforms":{` + waves + `}}`
					if slow {
						started <- path
						if path == "manage" {
							<-retry
							return ok(`{}`)
						}
						<-list
					}
					return ok(reply)
				})
				ask := func() string {
					if player {
						raw, err := c.WaveformNote("a", "genA", "", "a")
						if err != overtaken {
							t.Error("kept an old reason", raw, err)
						}
						return raw
					}
					raw, err := c.Activity("", "")
					if err != nil {
						t.Error(err)
					}
					return raw
				}
				listed, sent := make(chan string, 1), make(chan error, 1)
				if order != "asked during the retry" {
					go func() { listed <- ask() }()
					<-started
				}
				go func() { sent <- c.RetryWaveforms("a") }()
				<-started
				switch order {
				case "list ends first":
					close(list)
					listed <- <-listed
					close(retry)
				case "retry ends first":
					close(retry)
					sent <- <-sent
					close(list)
				default:
					listed <- ask() // answered without a request
					close(retry)
				}
				if raw, err := <-listed, <-sent; raw != "" || err != nil {
					t.Fatal("published an old list", raw, err)
				}
				slow = false
				waves = `"ready":2,"total":7,"waiting":5,"retrying":["a"]`
				if got := entries(viewOf(t, c)); got != "a=Waiting to start!+m4b+align g=Waveform ready+mp3" {
					t.Fatal(got)
				}
				if n := noteOf(t, c); n.Text != "Waveform waiting its turn." || !n.Poll {
					t.Fatal(n)
				}
			})
		}
	}
}

// The apps refresh at once when the count differs from the answer's. Every
// kind of answer needs it, or they would never stop asking.
func TestAnswersCarryThePathCount(t *testing.T) {
	for name, reply := range map[string]*Reply{
		"older server":   {Code: 200, Data: []byte(`{` + statusJobs + `}`)},
		"no activity":    {Code: 404},
		"current server": {Code: 200, Data: []byte(`{"jobs":[],"waveforms":{"ready":2,"total":7,"waiting":5}}`)},
	} {
		c := statusClient(t, func(string, string) (*Reply, error) { return reply, nil })
		c.wavePaths.Store(3)
		if v := viewOf(t, c); v.Paths != 3 {
			t.Fatal(name, v)
		}
		noteOf(t, c)
		for _, generation := range []string{"genA", "replaced"} {
			raw, err := c.WaveformNote("a", generation, "", "a")
			var n waveNote
			if err != nil || json.Unmarshal([]byte(raw), &n) != nil || n.Paths != 3 {
				t.Fatal(name, generation, raw, err)
			}
		}
	}
}

func TestActivityEdges(t *testing.T) {
	// The server says this book waits, even if the shelf might be behind.
	c := statusClient(t, func(path, _ string) (*Reply, error) {
		if path != "activity" {
			return nil, offline
		}
		return ok(`{"jobs":[],"waveforms":{"ready":6,"total":7,"waiting":1,"retrying":["b"]}}`)
	})
	if got := entries(viewOf(t, c)); got != "b=Waiting to start!" {
		t.Fatal(got)
	}
	// Rows need different keys even without job IDs, or with repeated ones.
	c = statusClient(t, func(string, string) (*Reply, error) { return &Reply{Code: 404}, nil })
	c.shelf.find("a").Analysis, c.shelf.find("b").Analysis = &job{State: "running"}, &job{State: "failed"}
	if got := entries(viewOf(t, c)); got != "align:a+align align:b+align" {
		t.Fatal(got)
	}
	c = statusClient(t, func(string, string) (*Reply, error) {
		return ok(`{"jobs":[{"id":"1","item":"a","kind":"m4b","state":"stopping"},{"id":"1","item":"g","kind":"m4b"}],"waveforms":{"ready":2,"total":2}}`)
	})
	c.waveCheck = &waveCheckup{2, true}
	if v := viewOf(t, c); entries(v) != "a+m4b" || v.Every != 10 {
		t.Fatal(entries(v), v.Every)
	}
	// Signing out during the catch-up is not an empty list.
	var closing *Client
	closing = statusClient(t, func(path, _ string) (*Reply, error) {
		if path == "activity" {
			return ok(`{"jobs":[],"waveforms":{"ready":6,"total":7,"waiting":1}}`)
		}
		closing.closed.Store(true)
		return nil, offline
	})
	if raw, err := closing.Activity("", ""); err != expired {
		t.Fatal(raw, err)
	}
	closing.closed.Store(false)
	if raw, err := closing.WaveformNote("a", "genA", "", "a"); err != expired {
		t.Fatal(raw, err)
	}
}
