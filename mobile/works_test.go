package mobile

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func ebook(id, pair string, copies ...string) edition {
	return edition{ID: id, Kind: "epub", Pair: pair, Generation: "gen-" + id, Title: "Gilgamesh", Author: "Unknown", Library: "house",
		Visibility: "shared", AudienceRevision: 1, Copies: copies, Tracks: []track{{Bytes: 26000, SHA256: strings.Repeat("e", 64)}}}
}
func recording(id, pair string) edition {
	b := ebook(id, pair)
	b.Kind, b.Tracks = "audio", []track{{Bytes: 90, Seconds: 3600, SHA256: strings.Repeat("a", 64)}}
	return b
}
func shelfOf(rows ...edition) library {
	s := library{Download: true, PrivateLibrariesV1: true, byID: map[string]int{},
		Libraries: []destination{{"house", "Household", "shared"}, {"annex", "Annex", "shared"}, {"mine", "Private", "private"}}}
	for _, b := range rows {
		s.byID[b.ID] = len(s.Items)
		s.Items = append(s.Items, b)
	}
	return s
}

// The books as sorted lists of IDs, whatever leads them.
func booksIn(s *library) (out []string) {
	for _, units := range s.grouped(false) {
		var ids []string
		for _, u := range units {
			for _, ed := range u.editions() {
				ids = append(ids, ed.ID)
			}
		}
		slices.Sort(ids)
		out = append(out, strings.Join(ids, " "))
	}
	slices.Sort(out)
	return out
}

func TestFilesOfOneBook(t *testing.T) {
	for name, test := range map[string]struct {
		rows []edition
		want []string
	}{
		"older server":         {[]edition{ebook("a", ""), ebook("b", "")}, []string{"a", "b"}},
		"both ways":            {[]edition{ebook("a", "", "b"), ebook("b", "", "a")}, []string{"a b"}},
		"one way":              {[]edition{ebook("a", ""), ebook("b", "", "a")}, []string{"a b"}},
		"through each other":   {[]edition{ebook("a", "", "b"), ebook("b", ""), ebook("c", "", "b"), ebook("d", "", "c")}, []string{"a b c d"}},
		"not in the catalog":   {[]edition{ebook("a", "", "gone", "gone"), ebook("b", "", "gone")}, []string{"a", "b"}},
		"itself":               {[]edition{ebook("a", "", "a", "a")}, []string{"a"}},
		"with an audiobook":    {[]edition{ebook("a", "s", "b"), recording("s", "a"), ebook("b", "", "a")}, []string{"a b s"}},
		"two narrations":       {[]edition{ebook("a", "s", "b"), recording("s", "a"), ebook("b", "r"), recording("r", "b")}, []string{"a b r s"}},
		"one-way pair":         {[]edition{ebook("a", "s"), recording("s", "")}, []string{"a", "s"}},
		"link to an audiobook": {[]edition{ebook("a", "", "s"), recording("s", "")}, []string{"a", "s"}},
		"same title only":      {[]edition{ebook("a", "", "b"), ebook("b", "", "a"), ebook("c", "")}, []string{"a b", "c"}},
	} {
		s := shelfOf(test.rows...)
		if got := booksIn(&s); !slices.Equal(got, test.want) {
			t.Errorf("%s: %q", name, got)
		}
		for i := range s.Items {
			if s.Items[i].Pair != test.rows[i].Pair || s.Items[i].Work != "" {
				t.Fatal("changed a row", name)
			}
		}
	}
	link := recording("s", "")
	link.Copies = []string{"a"}
	if s := shelfOf(ebook("a", ""), link); len(booksIn(&s)) != 2 {
		t.Fatal("followed a link from an audiobook")
	}
	// Identical files in two libraries, as before, but only on servers with
	// private libraries.
	a, b := ebook("a", ""), ebook("b", "")
	b.Generation, b.Library = a.Generation, "annex"
	s := shelfOf(a, b)
	if len(booksIn(&s)) != 1 {
		t.Fatal("identical files")
	}
	s.PrivateLibrariesV1 = false
	if len(booksIn(&s)) != 2 {
		t.Fatal("identical files on an older server")
	}
}

func TestLeadingFile(t *testing.T) {
	at := func(b edition, updated int64, paragraph int, finished bool) edition {
		b.Place = place{Updated: updated, Paragraph: paragraph, Finished: finished}
		if b.Kind == "audio" {
			b.Place.Seconds, b.Place.Paragraph = float64(paragraph), 0
		}
		return b
	}
	stored := func(b edition) edition { b.Stored = true; return b }
	private := func(b edition) edition { b.Visibility, b.Library = "private", "mine"; return b }
	for name, test := range map[string]struct {
		rows                      []edition
		lead, recent              string
		continues, continueRecent string
	}{
		"joined, never opened":        {[]edition{ebook("a", "", "b"), ebook("b", "s"), recording("s", "b")}, "b", "", "", ""},
		"joined over later opened":    {[]edition{at(ebook("a", "", "b"), 9, 4, false), ebook("b", "s"), recording("s", "b")}, "b", "", "a", "a"},
		"joined one opened later":     {[]edition{at(ebook("a", "", "b"), 5, 4, false), ebook("b", "s"), at(recording("s", "b"), 9, 40, false)}, "b", "s", "b", "s"},
		"last opened":                 {[]edition{at(ebook("a", "", "b"), 5, 4, false), at(ebook("b", ""), 9, 2, false)}, "b", "b", "b", "b"},
		"last opened is finished":     {[]edition{at(ebook("a", "", "b"), 5, 4, false), at(ebook("b", ""), 9, 2, true)}, "b", "", "a", "a"},
		"opened, nothing read":        {[]edition{ebook("a", "", "b"), at(ebook("b", ""), 9, 0, false)}, "b", "", "", ""},
		"private before shared":       {[]edition{ebook("a", "", "b"), private(ebook("b", ""))}, "b", "", "", ""},
		"smallest ID":                 {[]edition{ebook("b", "", "a"), ebook("a", "")}, "a", "", "", ""},
		"later pair of two":           {[]edition{ebook("a", "r", "b"), at(recording("r", "a"), 3, 9, false), ebook("b", "s"), at(recording("s", "b"), 7, 9, false)}, "b", "s", "b", "s"},
		"offline, spare is saved":     {[]edition{stored(ebook("a", "", "b")), ebook("b", "s"), recording("s", "b")}, "a", "", "", ""},
		"offline, audiobook is saved": {[]edition{ebook("a", "", "b"), ebook("b", "s"), stored(recording("s", "b"))}, "b", "", "", ""},
		"offline, opened isn't saved": {[]edition{stored(at(ebook("a", "", "b"), 3, 4, false)), at(ebook("b", ""), 9, 5, false)}, "a", "a", "b", "b"},
	} {
		s := shelfOf(test.rows...)
		rows := s.browse("Books", "", "", "", "", "", "")
		if len(rows) != 1 || rows[0].ID != test.lead || rows[0].RecentID != test.recent {
			t.Errorf("%s: %+v", name, rows)
		}
		rows = s.browse("Books", "", "", "", "continue", "recent", "")
		if test.continues == "" && len(rows) != 0 || test.continues != "" && (len(rows) != 1 || rows[0].ID != test.continues || rows[0].RecentID != test.continueRecent) {
			t.Errorf("%s, Continue: %+v", name, rows)
		}
	}
}

// Every filter looks at all files, and every list counts the book once.
func TestBookWithTwoFilesIsCountedOnce(t *testing.T) {
	first, sound, second := ebook("a", "s", "b"), recording("s", "a"), ebook("b", "", "a")
	first.Contributors, first.SeriesList, first.Genres = []person{{"p1", "Sin-leqi-unninni"}}, []series{{"epics", "Epics", "2"}}, []string{"Myth"}
	second.Contributors, second.SeriesList, second.Genres = []person{{"p1", "Sin-leqi-unninni"}, {"p2", "A. George"}},
		[]series{{"epics", "Epics", "7"}, {"tablets", "Tablets", "1"}}, []string{"Myth", "Poetry"}
	second.Title, second.ISBN, second.Tags, second.Added = "The Epic of Gilgamesh", "9780140449198", []string{"Clay"}, 50
	second.Place = place{Paragraph: 3, Updated: 70}
	other := ebook("other", "")
	other.Title, other.SeriesList = "Atrahasis", []series{{"epics", "Epics", "3"}}
	s := shelfOf(first, sound, second, other)
	s.Collections = []collection{{ID: "c", Name: "Shelf", Items: []string{"b"}}, {ID: "both", Name: "Twice", Items: []string{"b", "a", "s"}}}
	for _, test := range []struct{ kind, group, search, format, state, want string }{
		{"Books", "", "", "", "", "other a"},
		{"Books", "", "epic of", "", "", "a"},
		{"Books", "", "9780140449198", "", "", "a"},
		{"Books", "", "clay", "", "", "a"},
		{"Books", "", "tablets", "", "", "a"},
		{"Books", "", "", "epub", "", "other a"},
		{"Books", "", "", "audio", "", "a"},
		{"Books", "", "", "both", "", "a"},
		{"Books", "", "", "missing_audio", "", "other"},
		{"Books", "", "", "missing_epub", "", ""},
		{"Books", "", "", "", "current", "a"},
		{"Books", "", "", "", "new", "other"},
		{"Authors", "p1", "", "", "", "a"},
		{"Authors", "p2", "", "", "", "a"},
		{"Series", "epics", "", "", "", "a other"}, // 2 from the leading file, then 3
		{"Series", "tablets", "", "", "", "a"},
		{"Genres", "poetry", "", "", "", "a"},
		{"Collections", "c", "", "", "", "a"},
		{"Collections", "both", "", "", "", "a"},
	} {
		var ids []string
		for _, row := range s.browse(test.kind, test.group, test.search, test.format, test.state, "", "") {
			ids = append(ids, row.ID)
		}
		if got := strings.Join(ids, " "); got != test.want {
			t.Errorf("%+v: %q", test, got)
		}
	}
	for kind, want := range map[string]string{"Authors": "A. George 1, Sin-leqi-unninni 1", "Series": "Epics 2, Tablets 1", "Genres": "Myth 1, Poetry 1", "Collections": "Shelf 1, Twice 1"} {
		var got []string
		for _, row := range s.browse(kind, "", "", "", "", "", "") {
			got = append(got, fmt.Sprint(row.Name, " ", row.Count))
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("%s: %q", kind, got)
		}
	}
	row := s.browse("Books", "", "gilgamesh", "", "", "", "")[0]
	if row.Status != "In progress" || row.RecentID != "" || row.added != 50 || row.recent != 70 {
		t.Fatalf("a tile must not show the other file's place: %+v", row)
	}
	s.find("s").Place = place{Finished: true, Updated: 80}
	if row = s.browse("Books", "", "gilgamesh", "", "", "", "")[0]; row.Status != "Finished" {
		t.Fatalf("%+v", row)
	}
}

func TestFilterHidesFilesNotLinks(t *testing.T) {
	// Only the private copy links the two shared files.
	bridge := ebook("bridge", "s", "x")
	bridge.Library, bridge.Visibility = "mine", "private"
	sound, x := recording("s", "bridge"), ebook("x", "")
	x.Library = "annex"
	c := &Client{shelf: shelfOf(bridge, sound, x)}
	rows := func(branch, scope, format string) (ids string) {
		var got []tile
		if json.Unmarshal([]byte(c.BrowseScoped("Books", "", "", format, "", "", branch, scope)), &got) != nil {
			t.Fatal("browse")
		}
		for _, r := range got {
			ids += r.ID + " "
		}
		return ids
	}
	for _, test := range [][4]string{
		{"", "", "", "bridge "},
		{"", "shared", "", "x "}, // the ebook before the audiobook
		{"", "shared", "missing_epub", ""},
		{"", "shared", "missing_audio", ""},
		{"", "shared", "both", "x "},
		{"", "private", "", "bridge "},
		{"", "private", "missing_audio", "bridge "},
		{"house", "shared", "", "s "},
		{"house", "shared", "missing_epub", "s "},
		{"annex", "shared", "", "x "},
	} {
		if got := rows(test[0], test[1], test[2]); got != test[3] {
			t.Errorf("%q: %q", test, got)
		}
	}
	if c.shelf.find("bridge").Pair != "s" || c.shelf.find("x").Pair != "" {
		t.Fatal("changed a pair")
	}
	// The page lists all of them whatever the filter is.
	for _, id := range []string{"bridge", "s", "x"} {
		if got := editionsOf(t, c, id); len(got) != 3 || got[0].ID != id {
			t.Fatal(got)
		}
	}
}

func editionsOf(t *testing.T, c *Client, id string) (rows []editionRow) {
	t.Helper()
	if err := json.Unmarshal([]byte(c.Editions(id)), &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestEditionsTellFilesApart(t *testing.T) {
	spine := 4
	first, sound, second, third := ebook("a", "s", "b"), recording("s", "a"), ebook("b", ""), ebook("d", "", "b")
	sound.Narrators = []string{"R. Lane", "J. Orr"}
	second.Title, second.Tracks[0].Bytes, second.Place = "The Epic of Gilgamesh", 1_440_000, place{Spine: &spine, Updated: 5}
	third.Library, third.Visibility, third.Place = "mine", "private", place{Finished: true}
	c := &Client{shelf: shelfOf(first, sound, second, third)}
	want := []editionRow{
		{"a", "Ebook", "With audiobook · 26 KB · Household"},
		{"s", "Audiobook", "R. Lane, J. Orr · 1:00:00 · Household"},
		{"b", "Ebook", "The Epic of Gilgamesh · 1.4 MB · Household · Section 5"},
		{"d", "Ebook", "26 KB · Private · Finished"},
	}
	if got := editionsOf(t, c, "a"); !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	// From another file's page the titles compare to that one.
	got := editionsOf(t, c, "b")
	if got[0].ID != "b" || got[0].Detail != "1.4 MB · Household · Section 5" || got[1].ID != "a" || !strings.HasPrefix(got[1].Detail, "Gilgamesh · With") {
		t.Fatalf("%+v", got)
	}
	if got = editionsOf(t, c, "s"); got[0].ID != "s" || got[1].ID != "a" || len(got) != 4 {
		t.Fatalf("%+v", got)
	}
	c.shelf = shelfOf(ebook("a", "s"), recording("s", "a"), ebook("x", ""))
	for _, id := range []string{"a", "s", "x", "absent"} {
		if c.Editions(id) != "[]" {
			t.Fatal("nothing else to list", id)
		}
	}
	// Downloads without a saved list know no library names.
	c = &Client{local: true, shelf: shelfOf(ebook("a", "", "b"), ebook("b", ""))}
	c.shelf.Libraries, c.shelf.Items[1].Library, c.shelf.Items[0].Stored = nil, "annex", true
	if got = editionsOf(t, c, "a"); got[0].Detail != "26 KB · Shared · On this device" || got[1].Detail != "26 KB · Shared" {
		t.Fatalf("%+v", got)
	}
}

func TestCarListsRecordingsOnce(t *testing.T) {
	first, sound := ebook("a", "s", "b"), recording("s", "a")
	second, other := ebook("b", "r", "a"), recording("r", "b")
	twin := recording("twin", "")
	twin.Generation, twin.Library, twin.Visibility = sound.Generation, "mine", "private"
	c := &Client{shelf: shelfOf(first, sound, second, other, twin)}
	check := func(want ...string) {
		t.Helper()
		if got := viewed(t, c).RecordingIDs; !slices.Equal(got, want) {
			t.Fatal(got)
		}
	}
	check("s", "r") // two narrations of one book
	c.shelf.find("twin").Place = place{Seconds: 45, Updated: 9}
	check("twin", "r")
	if rows := c.shelf.browse("Books", "", "", "", "continue", "", ""); rows[0].RecentID != "twin" {
		t.Fatal("not the one that Continue opens", rows)
	}
	c.local = true
	check()
	c.shelf.find("s").Stored = true
	check("s")
}

func TestCollectionsHoldBooks(t *testing.T) {
	var writes []string
	revision := 1
	c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
		var f struct{ Action, Member string }
		json.Unmarshal([]byte(body), &f)
		writes = append(writes, f.Action+"/"+f.Member)
		revision++
		return ok(fmt.Sprintf(`{"revision":%d}`, revision))
	})
	hidden := ebook("d", "", "b")
	hidden.Library, hidden.Visibility = "mine", "private"
	next := shelfOf(ebook("a", "s", "b"), recording("s", "a"), ebook("b", ""), hidden)
	c.shelf.Items, c.shelf.byID = next.Items, next.byID
	c.shelf.Collections = []collection{{ID: "c", Name: "Epics", Items: []string{"b"}, Revision: 1}}
	// Any file means the book is in, from every other file.
	for _, id := range []string{"a", "s", "d"} {
		if err := c.Manage("add", "c", "", id, 1); err != conflict {
			t.Fatal(id, err)
		}
	}
	if err := c.ManageScoped("add", "c", "", "d", 1, "", "private"); err != nil {
		t.Fatal("a hidden file counted", err)
	}
	if err := c.ManageScoped("remove", "c", "", "a", 2, "", "shared"); err != nil || !slices.Equal(c.shelf.Collections[0].Items, []string{"d"}) {
		t.Fatal(err, c.shelf.Collections[0].Items)
	}
	if err := c.Manage("add", "c", "", "s", 3); err != conflict {
		t.Fatal(err)
	}
	if err := c.Manage("remove", "c", "", "s", 3); err != nil || len(c.shelf.Collections[0].Items) != 0 {
		t.Fatal(err)
	}
	if !slices.Equal(writes, []string{"add/d", "remove/b", "remove/d"}) {
		t.Fatal(writes)
	}
}

func TestRelatedLeavesOutTheWholeBook(t *testing.T) {
	first, second, before, after := ebook("a", "", "b"), ebook("b", ""), ebook("x", ""), ebook("y", "")
	before.Title, after.Title = "Etana", "Adapa"
	// Only the other file knows the series.
	second.SeriesList = []series{{"epics", "Epics", "2"}}
	before.SeriesList, after.SeriesList = []series{{"epics", "Epics", "1"}}, []series{{"epics", "Epics", "3"}}
	c := &Client{shelf: shelfOf(first, second, before, after)}
	for _, id := range []string{"a", "b"} {
		var rows []shelfRow
		if json.Unmarshal([]byte(c.Related(id)), &rows) != nil || len(rows) == 0 || rows[0].Group != "epics" || len(rows[0].Books) != 2 ||
			rows[0].Books[0].ID != "y" || rows[0].Books[1].ID != "x" {
			t.Fatalf("%s: %+v", id, rows)
		}
	}
}

// Copies are found one by one after a scan. They arrive under an open book.
func TestCopiesArriveByDelta(t *testing.T) {
	var next []edition
	dir := t.TempDir()
	c, _ := listedClient(t, dir, false, func(path, _, _, _, _ string) (*Reply, error) {
		if path != "catalog?since=base" && path != "catalog?since=next" {
			t.Fatal(path)
		}
		return savedPage(false, "next", "", next)
	})
	spare := *c.shelf.find("e")
	spare.ID, spare.Generation, spare.Pair, spare.Place = "spare", "genX", "", place{Paragraph: 8, Updated: 3}
	c.shelf.byID["spare"] = len(c.shelf.Items)
	c.shelf.Items = append(c.shelf.Items, spare)
	c.shelf.snapshot = "base"
	a := c.shelf.find("a")
	a.Timeline, a.Place.Seconds = 23, 7
	refreshed(t, c)
	before := viewed(t, c)
	if before.find("e").Work == before.find("spare").Work || !strings.Contains(c.View(), `"CopiesRevision":0`) {
		t.Fatal("setup")
	}
	next = []edition{*c.shelf.find("e")}
	next[0].Copies, next[0].Place = []string{"spare", "new", "spare"}, place{Paragraph: 99, Revision: 9}
	c.CheckLibraryAccessFor("e", "a")
	if c.AccessChanged() || c.shelf.find("a").Timeline != 23 || c.shelf.find("a").Place.Seconds != 7 || c.shelf.find("e").Place.Paragraph == 99 || c.shelf.find("e").Pair != "a" {
		t.Fatal("moved the reader")
	}
	after := viewed(t, c)
	if after.find("e").Work != after.find("spare").Work || after.find("a").Work != after.find("e").Work || !strings.Contains(c.View(), `"CopiesRevision":1`) {
		t.Fatal("not one book", encode(after.find("e").Copies))
	}
	// The same links in another order are no news.
	next[0].Copies = []string{"new", "spare"}
	c.CheckLibraryAccessFor("", "")
	if !strings.Contains(c.View(), `"CopiesRevision":1`) {
		t.Fatal("counted nothing new")
	}
	c.SaveLibrary()
	c.Disconnect()
	local := openSaved(t, dir)
	if rows := local.shelf.browse("Books", "", "", "epub", "", "", ""); len(rows) != 1 || rows[0].ID != "e" || local.shelf.find("spare").Place.Paragraph != 8 {
		t.Fatal("the saved list lost it", rows)
	}
}

func TestSavedLibraryShowsOneBook(t *testing.T) {
	for _, kind := range []string{"list", "downloads only", "older list"} {
		dir := t.TempDir()
		c, _ := listedClient(t, dir, true, nil)
		spare := *c.shelf.find("e")
		spare.ID, spare.Generation, spare.Pair, spare.Rating = "spare", "genX", "", 2
		c.shelf.byID["spare"] = len(c.shelf.Items)
		c.shelf.Items = append(c.shelf.Items, spare)
		if kind != "older list" {
			c.shelf.find("e").Copies = []string{"spare"}
		}
		refreshed(t, c)
		keep(t, c, "spare", "e")
		if kind == "list" {
			if err := c.Download("e", false); err != nil {
				t.Fatal(err)
			}
		}
		folder := c.waveDir
		c.Disconnect()
		if kind == "downloads only" {
			disk.Lock()
			removeList(folder)
			disk.Unlock()
		}
		local := openSaved(t, dir)
		rows := local.shelf.browse("Books", "", "", "epub", "", "", "")
		if want := map[string]int{"list": 1, "downloads only": 1, "older list": 2}[kind]; len(rows) != want {
			t.Fatal(kind, rows)
		}
		if kind == "list" && (rows[0].ID != "spare" || local.shelf.find("spare").Pair != "" || local.shelf.find("spare").Rating != 2 || local.shelf.find("e").Rating != 0) {
			t.Fatal("the saved file must lead and keep its own things", rows)
		}
		local.Disconnect()
	}
}

func TestGroupsWhileCopiesArrive(t *testing.T) {
	rows := []edition{ebook("a", "s"), recording("s", "a"), ebook("b", "")}
	var mu sync.Mutex
	links := 0
	dir := t.TempDir()
	c, _ := listedClient(t, dir, false, func(string, string, string, string, string) (*Reply, error) {
		mu.Lock()
		defer mu.Unlock()
		links++
		next := slices.Clone(rows[:1])
		next[0].Copies = []string{"b", fmt.Sprint("x", links)}
		return savedPage(false, fmt.Sprint("s", links), "", next)
	})
	next := shelfOf(rows...)
	c.shelf.Items, c.shelf.byID, c.shelf.snapshot, c.shelf.Collections = next.Items, next.byID, "base", nil
	refreshed(t, c)
	end := time.Now().Add(400 * time.Millisecond)
	var wait sync.WaitGroup
	for _, work := range []func(){
		func() { c.CheckLibraryAccessFor("", "") },
		func() { c.View() },
		func() { c.Browse("Books", "", "", "", "", "", "") },
		func() { c.BrowseScoped("Books", "", "", "", "", "", "", "shared") },
		func() { c.Related("a") },
		func() { c.Editions("a") },
		func() { c.SaveLibrary() },
	} {
		wait.Go(func() {
			for time.Now().Before(end) {
				work()
			}
		})
	}
	wait.Wait()
	if len(editionsOf(t, c, "b")) != 3 || c.copiesRevision.Load() < 2 {
		t.Fatal("setup")
	}
}
