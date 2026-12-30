package mobile

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRelated(t *testing.T) {
	volume := func(id, number string) edition {
		return edition{ID: id, Title: id, Kind: "epub", SeriesList: []series{{"series", "Salt Coast", number}}, Contributors: []person{{"author", "June Lane"}}, Genres: []string{"Mystery"}}
	}
	book := volume("b", "2")
	book.Pair = "voice"
	audio := volume("voice", "2")
	audio.Kind, audio.Pair = "audio", "b"
	audio.SeriesList = []series{{"second", "Second", "1"}}
	more := volume("other", "")
	more.SeriesList = nil
	other := edition{ID: "novel", Title: "novel", Kind: "epub", Genres: []string{"mystery"}}
	client := func(books ...edition) *Client {
		c := new(Client)
		c.shelf.Items = books
		c.shelf.byID = map[string]int{}
		for i, b := range books {
			c.shelf.byID[b.ID] = i
		}
		return c
	}
	rows := func(c *Client, id string) string {
		var list []shelfRow
		if err := json.Unmarshal([]byte(c.Related(id)), &list); err != nil {
			t.Fatal(err)
		}
		names := []string{}
		for _, r := range list {
			var ids []string
			for _, v := range r.Books {
				if v.Number != "" && r.Kind != "Series" {
					t.Fatal("unrelated number", v)
				}
				ids = append(ids, v.ID)
			}
			names = append(names, r.Heading+"="+strings.Join(ids, ","))
		}
		return strings.Join(names, ";")
	}
	first, last, mid := volume("a", "1"), volume("z", "10"), volume("half", "2.5")
	cat := client(first, book, audio, last, mid, more, other)
	for id, want := range map[string]string{
		"b": "half,z,a", "voice": "half,z,a", "a": "b,half,z", "z": "a,b,half", "half": "z,a,b",
	} {
		if got := rows(cat, id); got != "More in Salt Coast="+want+";More by June Lane=other" {
			t.Errorf("%s: %s", id, got)
		}
	}
	if got := rows(client(book, audio, other), "b"); got != "More in Mystery=novel" {
		t.Error(got)
	}
	second := volume("two", "2")
	second.SeriesList = []series{{"second", "Second", "2"}}
	if got := rows(client(book, audio, second), "b"); got != "More in Second=two" {
		t.Error(got)
	}
	if got := rows(client(book, audio), "b"); got != "" {
		t.Error(got)
	}
	if got := rows(client(book, audio, edition{ID: "solo", Kind: "audio"}), "b"); got != "From your library=solo" {
		t.Error(got)
	}
	many := []edition{book, audio}
	for i := 3; i < 26; i++ {
		n := fmt.Sprint(i)
		many = append(many, volume(n, n))
	}
	var cards []shelfRow
	if err := json.Unmarshal([]byte(client(many...).Related("b")), &cards); err != nil || len(cards) == 0 || len(cards[0].Books) != 12 {
		t.Fatal("unbounded shelf", err)
	}
}

func TestNarrationActions(t *testing.T) {
	c := new(Client)
	c.shelf.byID = map[string]int{"b": 0, "a": 1}
	c.shelf.Items = []edition{{ID: "b", Kind: "epub", Pair: "a"}, {ID: "a", Kind: "audio", Pair: "b", Tracks: []track{{Seconds: 60}}}}
	e, a := c.shelf.find("b"), c.shelf.find("a")
	check := func(s string) {
		t.Helper()
		if help := c.NarrationHelp("b"); (help == "") != c.CanFollow("b") || !strings.Contains(help, s) {
			t.Errorf("help=%q, expected %q", help, s)
		}
	}
	check("permission")
	c.shelf.Download = true
	check("match")
	check("Read Along")
	e.MapID, a.MapID = "map", "map"
	check("")
	e.Follow = "apart"
	check("Keep together")
	check("Read Along")
	e.Place.Finished = true
	check("unfinished")
	check("Read Along")
	a.ListeningHeld = true
	check("Resolve")
	check("Read Along")
}
