package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestTileFormatsFollowVisibleEditions(t *testing.T) {
	c := new(Client)
	testShelf(c)
	s := &c.shelf
	s.Download = false // A stream-only account can still see both editions.
	e, a := s.find("e"), s.find("a")
	e.Library, e.Visibility = "mine", "private"
	a.Library, a.Visibility = "house", "shared"
	check := func(branch, scope, id string, ebook, audio bool) {
		t.Helper()
		var rows []tile
		if err := json.Unmarshal([]byte(c.BrowseScoped("Books", "", "", "", "", "", branch, scope)), &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].ID != id || rows[0].HasEbook != ebook || rows[0].HasAudio != audio {
			t.Fatalf("formats in %q / %q: %+v", branch, scope, rows)
		}
	}
	check("", "", "e", true, true)
	check("", "private", "e", true, false)
	check("", "shared", "a", false, true)
	check("mine", "", "e", true, false)
	check("house", "", "a", false, true)

	// A one-way link in an older saved catalog must not group two cards.
	e.Pair = ""
	rows := s.browse("Books", "", "", "", "", "", "")
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	for _, row := range rows {
		if row.HasEbook != (row.ID == "e") || row.HasAudio != (row.ID == "a") {
			t.Fatal(row)
		}
	}
	var related []shelfRow
	if err := json.Unmarshal([]byte(c.Related("a")), &related); err != nil {
		t.Fatal(err)
	}
	if len(related) != 1 || len(related[0].Books) != 1 || related[0].Books[0].ID != "e" {
		t.Fatal("one-way link recommended the open audiobook", related)
	}
}

func TestTileFormatsAfterCollapsingCopies(t *testing.T) {
	c := new(Client)
	testShelf(c)
	s := &c.shelf
	s.PrivateLibrariesV1 = true
	// Two ebooks paired to copies of one recording. All books keeps the
	// private recording. Only its actual partner should show headphones.
	s.Items = append(s.Items,
		edition{ID: "copy", Kind: "audio", Generation: "genA", Pair: "other", Visibility: "private"},
		edition{ID: "other", Kind: "epub", Generation: "other", Pair: "copy"})
	s.byID["copy"], s.byID["other"] = 2, 3
	for _, id := range []string{"e", "other"} {
		var related []shelfRow
		if err := json.Unmarshal([]byte(c.RelatedScoped(id, "", "")), &related); err != nil {
			t.Fatal(err)
		}
		if len(related) != 1 || len(related[0].Books) != 1 {
			t.Fatal(related)
		}
		row := related[0].Books[0]
		if row.ID == id || !row.HasEbook || row.HasAudio != (row.ID == "other") {
			t.Fatal(row)
		}
	}
}

func TestGroupedSnapshot(t *testing.T) {
	serial := 0
	c := testClient(t, func(path, body, token, span, tag string) (*Reply, error) {
		serial++
		desc := func(id, pair, kind, title, lib, number, author string) edition {
			b := edition{ID: id, Pair: pair, Kind: kind, Title: title, Library: lib, Generation: "gen", Contributors: []person{{author, "Lane"}}, SeriesList: []series{{"series", "Coast", number}}, Tracks: []track{{Bytes: 123, Seconds: 100, SHA256: strings.Repeat("a", 64)}}}
			return b
		}
		first := desc("a", "e", "audio", "Voices", "two", "10", "y")
		first.Place = place{Seconds: 22, Updated: 5}
		first.Genres = []string{"Nature", "Drama", " Straße "}
		first.Tags = []string{"shore"}
		first.SeriesList = append(first.SeriesList, series{"voice", "Cycle", "1"})
		second := desc("e", "a", "epub", "Bracken", "one", "10", "x")
		second.Genres = []string{"nature"}
		second.Place = place{Finished: true, Updated: 2}
		if serial == 1 {
			return ok("{" + account + `,"snapshot":"one","cursor":"page2","collections":[{"id":"z","name":"Rainy days","items":["a","e"]},{"id":"empty","name":"Spare","items":[]},{"id":"two","name":"Top","shared":true,"items":["a","b"]}],"items":[` + encode(first) + "]}")
		}
		if path != "catalog?cursor=page2" {
			t.Fatal(path)
		}
		return ok("{" + account + `,"snapshot":"one","items":` + encode([]edition{second, desc("b", "", "epub", "Birch", "one", "2.5", "x"), desc("c", "", "epub", "Urban", "one", "2", "x")}) + "}")
	})
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ kind, id, q, format, state, lib, want string }{
		{"Books", "", "", "", "", "", "bec"}, {"Books", "", "drama", "epub", "current", "one", ""}, {"Books", "", "Rainy days", "audio", "finished", "two", "e"},
		{"Books", "", "shore", "both", "", "", "e"}, {"Books", "", "voices", "", "new", "", ""},
		{"Series", "series", "", "", "", "", "cbe"}, {"Series", "voice", "", "", "", "", "e"},
		{"Authors", "y", "", "", "", "", "bec"}, {"Authors", "x", "", "", "", "two", "e"},
		{"Collections", "two", "", "", "", "", "eb"}, {"Collections", "z", "", "", "", "", "e"}, {"Genres", "nature", "", "", "", "", "e"}, {"Genres", " Straße ", "", "", "", "", "e"},
	} {
		v := c.shelf.browse(test.kind, test.id, test.q, test.format, test.state, "", test.lib)
		ids := ""
		for _, b := range v {
			ids += b.ID
		}
		if ids != test.want {
			t.Errorf("%+v got %s", test, ids)
		}
	}
	for _, kind := range []string{"Genres", "Authors", "Series", "Collections"} {
		groups := c.shelf.browse(kind, "", "shore", "audio", "finished", "", "two")
		if len(groups) == 0 {
			t.Fatal("missing filtered directory", kind)
		}
		for _, group := range groups {
			if group.HasEbook || group.HasAudio {
				t.Fatal("directory advertised a format", group)
			}
			members := c.shelf.browse(kind, group.ID, "shore", "audio", "finished", "", "two")
			if len(members) != group.Count || group.Count != 1 || members[0].ID != "e" {
				t.Fatal("filtered stack", group)
			}
		}
		list := c.shelf.browse(kind, "", "", "", "", "", "")
		if kind == "Collections" && len(list) != 3 {
			t.Fatal(list)
		}
		for _, g := range list {
			members := c.shelf.browse(kind, g.ID, "", "", "", "", "")
			for i, id := range g.Covers {
				if id != members[i].ID {
					t.Fatalf("stack %v != %v", g, members)
				}
			}
			if g.Count != len(members) || len(g.Covers) != min(3, g.Count) {
				t.Fatal(g)
			}
		}
	}
	if got := c.shelf.browse("Books", "", "", "", "continue", "", "")[0].RecentID; got != "a" {
		t.Fatal(got)
	}
	c.shelf.find("a").Place.Finished = true
	c.shelf.find("e").Place = place{Paragraph: 2, Updated: 1}
	if got := c.shelf.browse("Books", "", "", "", "continue", "", "")[0].RecentID; got != "e" {
		t.Fatal(got)
	}
}
func TestIndependentConflictsAndRemoval(t *testing.T) {
	var calls int
	c := testClient(t, func(path, body, token, span, tag string) (*Reply, error) {
		if path != "change" {
			return nil, missing
		}
		var f fields
		_ = json.Unmarshal([]byte(body), &f)
		calls++
		if f["kind"] == "place" {
			return ok(`{"revision":1,"place":{"revision":1,"seconds":5}}`)
		}
		if f["action"] == "remove" {
			if f["base"] != float64(calls-4) {
				t.Fatal(body)
			}
			return ok(fmt.Sprintf(`{"revision":%d}`, calls-3))
		}
		return &Reply{Code: 409}, nil
	})
	testShelf(c)
	c.shelf.Metadata = true
	c.shelf.Collections = []collection{{ID: "shared", Shared: true}, {ID: "mine", Items: []string{"a", "e"}}}
	if c.Manage("remove", "shared", "", "a", 0) != denied || calls != 0 {
		t.Fatal("wrote shared")
	}
	if c.Manage("create", "", "Duplicate", "", 0) == nil || !errors.Is(c.Manage("metadata", "e", `{"title":"Test"}`, "", 0), conflict) {
		t.Fatal("edits should fail")
	}
	if err := c.Playback("a", 0, 5, ""); err != nil || c.NeedsReload() || calls != 3 {
		t.Fatal(err, calls)
	}
	if err := c.Manage("remove", "mine", "", "e", 0); err != nil || calls != 5 || len(c.shelf.Collections[1].Items) != 0 {
		t.Fatal(err, calls)
	}
}
func TestPrivateTools(t *testing.T) {
	c := testClient(t, func(path, body, token, span, tag string) (*Reply, error) {
		if path != "manage" || token != "first" {
			t.Fatal(path)
		}
		if body == `{"area":"settings"}` {
			return ok(`{"title":"Account","revision":"v1","sections":[{"actions":[{"id":"revoke","label":"Revoke","values":{"session":"fixed"}}]}]}`)
		}
		if body != `{"action":"revoke","area":"settings","revision":"v1","values":{"session":"fixed"}}` {
			t.Fatal(body)
		}
		return ok(`{"changed":true,"sections":[]}`)
	})
	testShelf(c)
	c.shelf.NativeManage = true
	for _, p := range []string{"/admin", "/../settings", "/upload", "https://other.invalid/settings", "/activity?job=../"} {
		if _, err := c.OpenTools(p); err != denied {
			t.Fatal(p, err)
		}
	}
	if _, err := c.OpenTools("/settings"); err != nil {
		t.Fatal(err)
	}
	v, err := c.Management("/settings", "", "")
	if err != nil || strings.Contains(v, "fixed") || c.Playback("a", 0, 22, "") != conflict {
		t.Fatal(v, err)
	}
	for handle := range c.tools.actions {
		if _, err = c.Management("/settings", handle, `{"session":"fake"}`); err != invalid {
			t.Fatal(err)
		}
		if _, err = c.Management("/settings", handle, "{}"); err != nil {
			t.Fatal(err)
		}
		if _, err = c.Management("/settings", handle, "{}"); err != conflict {
			t.Fatal(err)
		}
	}
}

func TestFollowEligibility(t *testing.T) {
	c := testClient(t, func(path, body, token, span, tag string) (*Reply, error) {
		t.Fatalf("unexpected request for held pair: %s", path)
		return nil, invalid
	})
	testShelf(c)
	if !c.CanFollow("e") {
		t.Fatal("missing eligible pair")
	}
	for _, id := range []string{"a", "e"} {
		for _, hold := range []func(*edition){
			func(b *edition) { b.Place.Finished = true },
			func(b *edition) { b.MigrationHeld = true },
			func(b *edition) { b.ListeningHeld = true },
			func(b *edition) { b.Held = []hold{{ID: "pending"}} },
			func(b *edition) { b.Follow = "apart" },
		} {
			testShelf(c)
			c.shelf.find("e").Place.Paragraph = 3
			c.shelf.find("a").Place.Seconds = 9
			hold(c.shelf.find(id))
			if c.CanFollow("e") || c.StartAlong("e", false) == nil || c.StartAlong("e", true) == nil {
				t.Fatal("accepted a blocked pair", id)
			}
		}
	}
}

func TestWorkStatusAndContinueAreIndependent(t *testing.T) {
	c := new(Client)
	testShelf(c)
	s := &c.shelf
	s.PrivateLibrariesV1 = true
	e, a := s.find("e"), s.find("a")
	e.Visibility, e.Library = "private", "personal"
	a.Visibility, a.Library = "shared", "house"
	s.Items = append(s.Items, edition{ID: "other", Kind: "audio", Visibility: "shared", Library: "house", Generation: "g", Place: place{Seconds: 30, Updated: 7}})
	s.byID["other"] = 2
	e, a = s.find("e"), s.find("a")
	browse := func(scope, state string) []tile {
		t.Helper()
		var rows []tile
		if err := json.Unmarshal([]byte(c.BrowseScoped("Books", "", "", "", state, "recent", "", scope)), &rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	for _, step := range []struct {
		ebook, sound place
		status, last string
	}{
		{place{}, place{}, "new", ""},
		{place{Paragraph: 1, Updated: 3}, place{Seconds: 6, Updated: 4}, "current", "a"},
		{place{Paragraph: 1, Updated: 6}, place{Seconds: 6, Updated: 4}, "current", "e"},
		{place{Finished: true, Updated: 10}, place{Seconds: 5, Updated: 4}, "finished", "a"},
		{place{Paragraph: 2, Updated: 3}, place{Finished: true, Updated: 9}, "finished", "e"},
		{place{Finished: true}, place{Finished: true}, "finished", ""},
	} {
		e.Place, a.Place = step.ebook, step.sound
		for _, state := range []string{"new", "current", "finished"} {
			rows := browse("", state)
			var count int
			for _, row := range rows {
				if row.ID == "e" {
					count++
				}
			}
			if (state == step.status && count != 1) || (state != step.status && count != 0) {
				t.Fatalf("%+v in %s: %+v", step, state, rows)
			}
		}
		rows := browse("", "continue")
		if rows[0].ID != "other" || step.last == "" && len(rows) != 1 || step.last != "" && (len(rows) != 2 || rows[1].RecentID != step.last) {
			t.Fatalf("Continue ordered by finished place: %+v: %+v", step, rows)
		}
		if step.sound.Finished && !step.ebook.Finished && (len(browse("private", "current")) != 1 || len(browse("private", "finished")) != 0) {
			t.Fatal("hidden companion affected private status")
		}
	}
	for _, branch := range []string{"unknown", "revoked"} {
		if c.BrowseScoped("Books", "", "", "", "", "", branch, "shared") != "[]" {
			t.Fatal("unavailable library changed scope")
		}
	}
}

func TestActivityKeepsJobIdentity(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		c := testClient(t, func(path, body, token, span, tag string) (*Reply, error) {
			if path != "activity" {
				t.Fatal(path)
			}
			if fallback {
				return &Reply{Code: 404}, nil
			}
			return ok(`{"jobs":[{"id":"same","item":"a","ebook":"e","kind":"align","revision":7,"cause":"mismatch","state":"failed"},{"id":"hidden","item":"a","ebook":"gone","kind":"align"}]}`)
		})
		testShelf(c)
		c.shelf.find("a").Analysis = &job{ID: "same", Revision: 8, Cause: "mismatch", State: "failed"}
		raw, err := c.Activity()
		var rows []activity
		want := int64(7)
		if fallback {
			want = 8
		}
		if err != nil || json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != 1 || rows[0].Revision == nil || *rows[0].Revision != want || rows[0].Cause != "mismatch" || rows[0].ID != "same" {
			t.Fatalf("fallback=%t: %s %v", fallback, raw, err)
		}
	}
}

func TestActivityAfterRejectedCancellation(t *testing.T) {
	c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
		switch path {
		case "items/e":
			return ok(encode(edition{ID: "e", Kind: "epub", Pair: "a", Generation: "genE",
				PairRevision: 4, MapID: "m", Analysis: &job{ID: "request", State: "running", Revision: 8, CanCancel: new(true)}}))
		case "activity":
			return ok(`{"jobs":[{"id":"request","kind":"align","item":"a","ebook":"e","state":"running","revision":8}]}`)
		default:
			t.Fatal("must not cancel a different revision", path)
			return nil, invalid
		}
	})
	testShelf(c)
	c.shelf.Analyze = false
	for i := range c.shelf.Items {
		c.shelf.Items[i].Analysis = &job{ID: "request", Revision: 7, State: "requested", CanCancel: new(true)}
	}
	if err := c.AnalysisAction("e", "cancel", "request", 7); err != conflict || c.NeedsReload() {
		t.Fatal("expected stale confirmation without blocking the library", err)
	}
	// Native clients reinstall this listing even when the action fails.
	var listing library
	var rows []activity
	raw, err := c.Activity()
	if err != nil || json.Unmarshal([]byte(c.View()), &listing) != nil ||
		json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != 1 || rows[0].Refresh || rows[0].Revision == nil || len(listing.Items) != 2 {
		t.Fatal("expected a reconciled activity row", err)
	}
	for i, item := range listing.Items {
		if !item.Analysis.matches(rows[0].ID, *rows[0].Revision) || item.Analysis.State != "running" ||
			!canAnalyze(item, listing.Items[1-i], "cancel", listing.Analyze) {
			t.Fatal("missing updated cancellation action on", item.ID)
		}
	}
}

func TestActivityRefreshesChangedAnalysisWithoutReplacingProgress(t *testing.T) {
	next := &job{ID: "request", State: "running", Revision: 9, CanCancel: new(true)}
	c := testClient(t, func(path, body, token, span, tag string) (*Reply, error) {
		switch path {
		case "activity":
			return ok(`{"jobs":[{"id":"request","kind":"align","item":"a","ebook":"e","state":"running","revision":9},
				{"id":"old","kind":"align","item":"a","ebook":"e","state":"complete","revision":1,"refresh":true}]}`)
		case "items/e":
			return ok(encode(edition{ID: "e", Kind: "epub", Pair: "a", Generation: "genE",
				PairRevision: 4, MapID: "m", Analysis: next}))
		default:
			t.Fatal(path)
			return nil, invalid
		}
	})
	testShelf(c)
	for i := range c.shelf.Items {
		c.shelf.Items[i].Analysis = &job{ID: "request", Revision: 7, State: "requested"}
	}
	c.shelf.find("e").Place.Paragraph = 24
	check := func(refresh bool) {
		raw, err := c.Activity()
		var rows []activity
		if err != nil || json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != 2 ||
			rows[0].Refresh != refresh || rows[1].Refresh {
			t.Fatalf("activity refresh=%v: %s %v", refresh, raw, err)
		}
	}
	check(true)
	if err := c.Poll("e"); err != nil {
		t.Fatal(err)
	}
	check(false)
	e, a := c.shelf.find("e"), c.shelf.find("a")
	if !e.Analysis.matches(next.ID, next.Revision) || e.Analysis.State != "running" ||
		!canAnalyze(*e, *a, "cancel", false) || e.Place.Paragraph != 24 {
		t.Fatal("expected current cancellation rights and original place")
	}
}
