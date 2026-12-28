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
