package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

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
		{"Books", "", "", "", "", "", "bec"}, {"Books", "", "drama", "epub", "current", "one", "e"}, {"Books", "", "Rainy days", "audio", "finished", "two", "e"},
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
		groups := c.shelf.browse(kind, "", "shore", "audio", "current", "", "two")
		if len(groups) == 0 {
			t.Fatal("missing filtered directory", kind)
		}
		for _, group := range groups {
			members := c.shelf.browse(kind, group.ID, "shore", "audio", "current", "", "two")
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
	if got := c.shelf.browse("Books", "", "", "", "current", "", "")[0].RecentID; got != "a" {
		t.Fatal(got)
	}
	c.shelf.find("a").Place.Finished = true
	c.shelf.find("e").Place = place{Paragraph: 2, Updated: 1}
	if got := c.shelf.browse("Books", "", "", "", "current", "", "")[0].RecentID; got != "e" {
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
	var closed bool
	c := testClient(t, func(path, body, token, span, tag string) (*Reply, error) {
		if path == "tools/close" && body == `{"id":"session"}` {
			closed = true
			return ok("{}")
		}
		if path == "tools" {
			return ok(`{"ticket":"synthetic-ticket","id":"session"}`)
		}
		return nil, invalid
	})
	testShelf(c)
	c.shelf.Tools = true
	for _, p := range []string{"https://other.invalid/settings", "https://test.invalid:8080/settings", "https://test.invalid@other.invalid/settings", "https://test.invalid/web/sign-in", "https://test.invalid/web/sign-out", "https://test.invalid/read/a", "https://test.invalid/web/output/a", "https://test.invalid/web/download/e/1", "https://test.invalid/convert/../read/e", "http://test.invalid/upload"} {
		if c.ToolPage(p) {
			t.Fatal(p)
		}
	}
	if _, err := c.OpenTools("/admin"); err != denied {
		t.Fatal(err)
	}
	v, err := c.OpenTools("/settings")
	if err != nil || !strings.Contains(v, "synthetic-ticket") || strings.Contains(c.View(), "synthetic-ticket") {
		t.Fatal("invalid handoff")
	}
	if c.Playback("a", 0, 22, "") != conflict {
		t.Fatal("play while in tools")
	}
	c.Close()
	if !closed {
		t.Fatal("unrevoked session")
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
