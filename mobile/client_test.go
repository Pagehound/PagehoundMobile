package mobile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type fixture func(path, body, token, span, tag string) (*Reply, error)

func (f fixture) Fetch(method, address, body, token, span, tag string, limit int64) (*Reply, error) {
	if !strings.HasPrefix(address, "https://test.invalid/v1/") {
		return nil, errors.New("wrong origin")
	}
	return f(strings.TrimPrefix(address, "https://test.invalid/v1/"), body, token, span, tag)
}
func (f fixture) Cancel() {}

const account = `"product":"Pagehound","instance":"test","version":1,"generation":1234567890123456789,"userId":"reader"`

func ok(s string) (*Reply, error) { return &Reply{Code: 200, Data: []byte(s)}, nil }
func testClient(t *testing.T, f fixture) *Client {
	t.Helper()
	c, err := Connect("test.invalid", "reader", "fixture", fixture(func(path, body, token, span, tag string) (*Reply, error) {
		switch path {
		case "info", "session":
			if token != "" {
				t.Error("credentials on public route")
			}
			if path == "info" {
				return ok("{" + account + "}")
			}
			return ok("{" + account + `,"accessToken":"first","refreshToken":"rotate"}`)
		case "logout":
			return ok("{}")
		}
		return f(path, body, token, span, tag)
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}
func testShelf(c *Client) {
	zero := 0
	c.shelf = library{Download: true, Manage: true, Analyze: true, byID: map[string]int{"a": 0, "e": 1}, Items: []edition{
		{ID: "a", Pair: "e", Generation: "genA", Kind: "audio", MapID: "m", Follow: "together", Tracks: []track{{Bytes: 8, Seconds: 30, SHA256: strings.Repeat("a", 64)}, {Bytes: 7, Offset: 30, Seconds: 40, SHA256: strings.Repeat("b", 64)}}},
		{ID: "e", Pair: "a", Generation: "genE", Kind: "epub", MapID: "m", Follow: "together", Place: place{Spine: &zero}, PairRevision: 4, FollowRevision: 3},
	}}
}
func TestHTTPSAndOrigin(t *testing.T) {
	for _, bad := range []string{"http://test", "https://reader@host", "https://host/a", "https://host?x", "//host", "https://host#hash", "https://a%2fb", "https://a\\b"} {
		if _, err := origin(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if address, err := origin("example.org:8443/"); err != nil || address != "https://example.org:8443" {
		t.Fatal(address, err)
	}
	var called atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Add(1)
		http.Redirect(w, r, "/other", 302)
	}))
	defer server.Close()
	c := testClient(t, nil)
	c.transport = nil
	c.origin = server.URL
	c.http.Transport = server.Client().Transport
	if _, err := c.request("/v1/info", "", "", "", 100); err == nil || called.Load() != 1 {
		t.Fatal(err, called.Load())
	}
}
func TestSingleFlightAndRanges(t *testing.T) {
	var rotations atomic.Int32
	tag := "\"" + strings.Repeat("a", 64) + "\""
	c := testClient(t, func(path, body, token, span, etag string) (*Reply, error) {
		if path == "refresh" {
			if token != "" || body != `{"refreshToken":"rotate"}` {
				t.Error("bad refresh")
			}
			rotations.Add(1)
			return ok("{" + account + `,"accessToken":"second","refreshToken":"next"}`)
		}
		if token == "first" {
			return &Reply{Code: 401}, nil
		}
		if path != "playback/a/1" || token != "second" || span != "bytes=3-7" || etag != tag {
			t.Error("incorrect media request")
		}
		return &Reply{206, []byte("12345"), "bytes 3-7/8", tag}, nil
	})
	testShelf(c)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := c.Audio("a", "genA", 0, 3, 8)
			if err != nil || string(data) != "12345" {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if rotations.Load() != 1 || c.TrackAt("a", 30) != 1 || c.TrackAt("a", 29.99) != 0 {
		t.Fatal("refresh or track boundary")
	}
}
func TestRejectRangeSubstitution(t *testing.T) {
	for _, repl := range []Reply{{Code: 200}, {206, []byte("ab"), "bytes 1-2/8", "bad"}, {206, []byte("ab"), "bytes 2-3/8", "\"" + strings.Repeat("a", 64) + "\""}, {206, []byte("a"), "bytes 1-2/8", "\"" + strings.Repeat("a", 64) + "\""}} {
		c := testClient(t, func(_, _, _, _, _ string) (*Reply, error) { return &repl, nil })
		testShelf(c)
		if _, err := c.Audio("a", "genA", 0, 1, 2); err == nil {
			t.Fatal("bad range accepted")
		}
	}
}
func TestExpiredClearsLogin(t *testing.T) {
	c := testClient(t, func(_, _, _, _, _ string) (*Reply, error) { return &Reply{Code: 401}, nil })
	testShelf(c)
	if _, err := c.Cover("a"); err != expired || !c.Closed() || c.sessionInfo().AccessToken != "" || len(c.shelf.Items) != 0 {
		t.Fatal("session survived expiry")
	}
}
func TestStagedCatalog(t *testing.T) {
	count := 0
	c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
		count++
		if count == 2 {
			return &Reply{Code: 410}, nil
		}
		cursor := ""
		if count == 1 || count == 3 {
			cursor = "page+2"
		}
		if count == 4 && path != "catalog?cursor=page%2B2" {
			t.Error(path)
		}
		return ok(fmt.Sprintf(`{%s,"cursor":%q,"snapshot":"current","items":[{"kind":"epub","id":"book%d","generation":"x","tracks":[{"sha256":"%s","bytes":1}],"place":{"spine":null}}]}`, account, cursor, count, strings.Repeat("0", 64)))
	})
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	if len(c.shelf.Items) != 2 || c.shelf.find("book1") != nil || c.shelf.find("book3").Place.Spine != nil {
		t.Fatal(c.View())
	}
}
func TestReceiptsAndConflicts(t *testing.T) {
	var calls []string
	c := testClient(t, func(_, body, _, _, _ string) (*Reply, error) {
		calls = append(calls, body)
		switch len(calls) {
		case 1:
			return nil, errors.New("dropped")
		case 2:
			return ok(`{"revision":5,"otherRevision":6}`)
		default:
			return &Reply{Code: 409}, nil
		}
	})
	testShelf(c)
	if err := c.Change("e", "rating", "", 5, 0, 0); err != nil {
		t.Fatal(err)
	}
	if calls[0] != calls[1] || c.shelf.find("a").RatingRevision != 6 {
		t.Fatal("retry changed identity or lost receipt")
	}
	for range 2 {
		if err := c.Change("e", "rating", "", 2, 0, 0); err != conflict {
			t.Fatal(err)
		}
	}
	if c.shelf.find("e").Rating != 5 || c.shelf.find("a").Rating != 5 {
		t.Fatal("a rejected rating displaced the confirmed stars")
	}
	if len(calls) != 3 || c.NeedsReload() {
		t.Fatal("resent conflict")
	}
}
func TestMarkers(t *testing.T) {
	rows := []string{"Café’s ONE 42", "二", "after"}
	if fingerprint(rows) != fingerprint([]string{"cafe's one 42 after"}) {
		t.Fatal("legacy profile")
	}
	var changes []fields
	c := testClient(t, func(_, body, _, _, _ string) (*Reply, error) {
		var change fields
		if json.Unmarshal([]byte(body), &change) != nil {
			t.Error("bad edit")
		}
		changes = append(changes, change)
		return ok(`{"revision":4,"place":{"revision":4,"spine":0,"paragraph":2},"otherPlace":{"revision":2,"seconds":13},"tied":true}`)
	})
	testShelf(c)
	e := c.shelf.Items[1]
	a := c.shelf.Items[0]
	m := cueMap{Version: 1, ID: "m", Audio: "a", Ebook: "e", EbookGeneration: "genE", AudioGeneration: "genA", Tracks: a.Tracks, Spine: []section{fingerprint(rows)}, Anchors: [][4]int64{{0, 0, 0, 0}, {1000, 1, 0, 0}, {13000, 3, 0, 2}}, Gaps: [][2]int64{{1001, 13000}, {13001, 70000}}, validated: map[int]bool{}}
	if !m.valid(e, a) {
		t.Fatal("rejected map without optional profile")
	}
	c.active = &m
	if c.verify(e, 0, 1, []string{"changed"}) || !c.verify(e, 0, 1, rows) {
		t.Fatal("wrong section validation")
	}
	if c.Cue("a", 1.001) != -1 || c.Cue("a", 13) != 2 || c.Cue("a", .5) != 0 || c.Cue("different", 13) != -1 {
		t.Fatal("gap or pairing")
	}
	if err := c.Change("e", "place", "consent", 0, 0, 2); err != nil {
		t.Fatal(err)
	}
	anchor := changes[0]["anchor"].(map[string]any)
	if anchor["word"] != float64(3) || anchor["version"] != float64(1) || changes[0]["otherGeneration"] != "genA" || !c.shelf.Items[1].Tied || c.shelf.Items[0].Place.Seconds != 13 {
		t.Fatal(changes)
	}
	if err := c.Change("e", "place", "", 0, 0, 1); err != nil || changes[1]["anchor"] != nil || changes[1]["otherBase"] != float64(2) {
		t.Fatal(changes, err)
	}
	if c.Change("e", "place", "consent", 0, 0, 1) == nil || c.NeedsReload() {
		t.Fatal("invented a match")
	}
	m.Anchors[1][1] = 0
	if m.valid(e, a) {
		t.Fatal("duplicate word")
	}
	m.Anchors[1][1] = 1
	m.AudioGeneration = "old"
	if m.valid(e, a) {
		t.Fatal("generation mismatch")
	}
}
func TestParagraphs(t *testing.T) {
	rows, err := paragraphs([]byte(`<!DOCTYPE html><html><body><h1>Heading</h1><p>Hello&#32;<b>there</b>&nbsp;!</p><script>hidden</script><div hidden="hidden">hidden</div><p>One<br/>Two</p></body></html>`))
	if err != nil || strings.Join(rows, "|") != "Heading|Hello there !|One|Two" {
		t.Fatal(rows, err)
	}
	if _, err = paragraphs(bytes.Repeat([]byte("<div>"), 90)); err == nil {
		t.Fatal("depth")
	}
}

func TestJobControlsRetainReadingProgress(t *testing.T) {
	var calls int
	c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
		switch path {
		case "items/e":
			return ok(`{"id":"e","generation":"genE","pair":"a","pairRevision":4,"place":{"revision":44,"paragraph":6},"analysis":{"revision":12,"id":"job","state":"paused","progress":45}}`)
		case "change":
			calls++
			var f fields
			if json.Unmarshal([]byte(body), &f) != nil || f["kind"] != "analysis" || f["item"] != "e" || f["action"] != "pause" || f["job"] != "job" || f["base"] != float64(11) || f["pairRevision"] != float64(4) || f["otherGeneration"] != "genA" {
				t.Fatal("unexpected server job action")
			}
			return ok(`{"revision":12,"otherRevision":12}`)
		}
		t.Fatal(path)
		return nil, invalid
	})
	testShelf(c)
	c.shelf.Analyze = true
	e := c.shelf.find("e")
	e.Analysis = &job{ID: "job", Revision: 11, State: "running"}
	e.Place.Revision = 3
	if err := c.Change("e", "analysis", "pause", 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || e.Analysis.State != "paused" || c.shelf.find("a").Analysis.Progress != 45 || e.Place.Revision != 3 || e.MapID != "" {
		t.Fatal("stale job, map, or overwritten position")
	}
}

// A main-thread save queued behind a slow reading receipt must not overwrite
// its newly synchronized companion. Normal saves on the new timeline continue.
func TestPlaybackAfterReadingMove(t *testing.T) {
	var observations []float64
	inFlight, release := make(chan struct{}), make(chan struct{})
	c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
		var f fields
		if path != "change" || json.Unmarshal([]byte(body), &f) != nil {
			return nil, invalid
		}
		if f["item"] == "e" {
			close(inFlight)
			<-release
			return ok(`{"revision":1,"place":{"revision":1,"spine":1,"paragraph":6},"otherPlace":{"seconds":41.6,"revision":2},"tied":true}`)
		}
		if f["base"] != float64(2+len(observations)) {
			t.Error("wrong observation revision", f["base"])
		}
		at := f["seconds"].(float64)
		observations = append(observations, at)
		return ok(fmt.Sprintf(`{"revision":1,"place":{"revision":%d,"seconds":%v}}`, 2+len(observations), at))
	})
	testShelf(c)
	old, _ := c.item("a")
	reading, queued := make(chan error, 1), make(chan error, 1)
	go func() { reading <- c.Change("e", "place", "", 0, 1, 6) }()
	<-inFlight
	go func() { queued <- c.Playback("a", old.Timeline, 27, "") }()
	close(release)
	if err := <-reading; err != nil {
		t.Fatal(err)
	}
	if err := <-queued; err != nil {
		t.Fatal(err)
	}
	moved, _ := c.item("a")
	if moved.Timeline == old.Timeline || moved.Place.Seconds != 41.6 || len(observations) != 0 {
		t.Fatal("old observation reached the server")
	}
	for _, at := range []float64{56.6, 57} {
		if err := c.Playback("a", moved.Timeline, at, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Playback("a", old.Timeline, 70, "finished"); err != nil {
		t.Fatal(err)
	}
	if len(observations) != 2 || observations[0] != 56.6 || observations[1] != 57 {
		t.Fatal("autosave or pause reversed movement", observations)
	}
}
