package mobile

import (
	"encoding/json"
	"os"
	"testing"
)

// This test intentionally accepts only the loopback fixture, and is never
// run implicitly against a developer's configured server.
func TestIsolatedServer(t *testing.T) {
	if os.Getenv("PAGEHOUND_FIXTURE") != "1" {
		t.Skip("use the disposable Bracken fixture")
	}
	c, err := Connect("https://127.0.0.1:29432", "reader", "synthetic-fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.Reload(); err != nil {
		t.Fatal(err)
	}
	var e, a edition
	for _, b := range c.shelf.Items {
		if b.Title == "Bracken" {
			if b.Kind == "epub" {
				e = b
			} else {
				a = b
			}
		}
	}
	if e.ID == "" || a.ID == "" {
		t.Fatal("missing editions")
	}
	if _, err = c.Audio(a.ID, a.Generation, 0, 20, 14); err != nil {
		t.Fatal(err)
	}
	page, err := c.Section(e.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !c.hasMap(e.MapID) || c.Cue(a.ID, 9) != 2 {
		t.Fatal("missing map", page)
	}
	if _, ok := c.word(e, 0, 2); !ok {
		t.Fatal("missing anchor", page)
	}
	if err = c.Change(e.ID, "place", "consent", 0, 0, 2); err != nil {
		t.Fatal(err)
	}
	saved, _ := c.item(a.ID)
	if !saved.Tied || saved.Place.Seconds != 9 {
		t.Fatalf("cue did not tie companion at 9s (%v, %v)", saved.Tied, saved.Place.Seconds)
	}
	if len(a.Tracks) != 2 || c.TrackAt(a.ID, 40) != 1 {
		t.Fatal("track boundary")
	}
	if _, err = c.Audio(a.ID, a.Generation, 1, 0, 100); err != nil {
		t.Fatal("second track", err)
	}
	if c.Cue(a.ID, 25) != 100001 {
		t.Fatal("missing second section cue")
	}
	if _, ok := c.word(e, 1, 0); ok {
		t.Fatal("trusted destination before checking text")
	}
	if _, err = c.Section(e.ID, 1); err != nil {
		t.Fatal("second section", err)
	}
	if word, ok := c.word(e, 1, 0); !ok || word != 25 {
		t.Fatal("missing destination word", word)
	}
	if err = c.Change(e.ID, "place", "consent", 0, 1, 0); err != nil {
		t.Fatal("section jump", err)
	}
	if companion, _ := c.item(a.ID); !companion.Tied || companion.Place.Seconds != 25 {
		t.Fatal("second section did not move recording")
	}
	if err = c.Poll(e.ID); err != nil {
		t.Fatal("job state", err)
	}
	if err = c.Change(e.ID, "rating", "", 4, 0, 0); err != nil {
		t.Fatal("rating", err)
	}
	if err = c.Change(e.ID, "bookmark", "Gates", 0, 0, 1); err != nil {
		t.Fatal("mark", err)
	}
	edited, _ := c.item(e.ID)
	key := edited.Bookmarks[len(edited.Bookmarks)-1].ID
	if err = c.Reload(); err != nil {
		t.Fatal(err)
	}
	recording, _ := c.item(a.ID)
	if recording.Rating != 4 {
		t.Fatal("paired rating missing")
	}
	if err = c.Change(e.ID, "unbookmark", key, 0, 0, 0); err != nil {
		t.Fatal("remove mark", err)
	}
	for _, mode := range []string{"apart", "together", "ask"} {
		if err = c.Change(e.ID, "follow", mode, 0, 0, 0); err != nil {
			t.Fatal("follow", mode, err)
		}
	}
	if err = c.Change(a.ID, "place", "consent", 10, 0, 0); err != nil {
		t.Fatal("listen", err)
	}
	if after, _ := c.item(e.ID); !after.Tied || after.Place.Paragraph != 2 {
		t.Fatal("listening position did not tie")
	}
	t.Log("verified range, section, server job status, cue, both directions, rating, bookmark and follow")
}

// An opt-in fixture test with two independently authenticated devices.
func TestIsolatedAppearance(t *testing.T) {
	if os.Getenv("PAGEHOUND_FIXTURE") != "1" {
		t.Skip("use the disposable Autumn fixture")
	}
	open := func() *Client {
		c, err := Connect("127.0.0.1:29432", "reader", "synthetic-fixture", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	first, second := open(), open()
	edit := func(c *Client, rev, mode, main, night string) appearance {
		t.Helper()
		s, err := c.Appearance(rev, mode, main, night)
		var result appearance
		if err != nil || json.Unmarshal([]byte(s), &result) != nil {
			t.Fatal("appearance request failed", err)
		}
		return result
	}
	a := edit(first, "", "", "", "")
	if a.Unsupported {
		t.Skip("server without account themes")
	}
	generated := false
	for _, item := range a.Themes {
		if item.ID == "autumn" && item.Dark.Generated {
			generated = true
		}
	}
	if !generated {
		t.Fatal("expected synthetic Autumn with a server-generated dark variant")
	}
	other := edit(second, "", "", "", "")
	mode := "day"
	if a.Mode == mode {
		mode = "contrast"
	}
	b := edit(first, a.Revision, mode, "autumn", "same")
	if b.Mode != mode || b.Theme != "autumn" || b.Night != "same" || b.Conflict || b.Revision == a.Revision {
		t.Fatal("first edit")
	}
	winner := edit(second, other.Revision, "light", "paper", "")
	if !winner.Conflict || winner.Mode != b.Mode || winner.Revision != b.Revision {
		t.Fatal("stale choice was not reconciled")
	}
	restored := edit(second, winner.Revision, a.Mode, a.Theme, a.Night)
	if restored.Conflict || restored.Mode != a.Mode || restored.Theme != a.Theme || restored.Night != a.Night {
		t.Fatal("explicit restore")
	}
}
