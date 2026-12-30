package mobile

import (
	"encoding/json"
	"os"
	"strings"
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
	if err = c.Change(a.ID, "rating", "", 0, 0, 0); err != nil {
		t.Fatal("clear rating", err)
	}
	if err = c.Reload(); err != nil || c.shelf.find(e.ID).Rating != 0 || c.shelf.find(a.ID).Rating != 0 {
		t.Fatal("paired rating survived clear", err)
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

// The expanded fixture is disposable. Exercise the actual receipts and reload
// from the server so a local optimistic update cannot mask a rejected change.
func TestIsolatedLibrary(t *testing.T) {
	if os.Getenv("PAGEHOUND_LIBRARY_FIXTURE") != "1" {
		t.Skip("requires scripts/fixture.py --library")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	open := func(name string) *Client {
		t.Helper()
		c, err := Connect("127.0.0.1:29432", name, "synthetic-fixture", nil)
		check(err)
		t.Cleanup(c.Close)
		check(c.Reload())
		return c
	}
	c := open("reader")
	var b, a edition
	for _, v := range c.shelf.Items {
		if v.Title == "Hearth" {
			b = v
		}
		if v.Title == "Bracken" && v.Kind == "audio" {
			a = v
		}
	}
	if b.ID == "" || a.ID == "" || !c.shelf.BookmarkNotes || !c.shelf.Metadata || !c.shelf.NativeManage || len(c.shelf.Collections) < 5 {
		t.Fatal("need full fixture")
	}
	if !strings.Contains(a.Description, "<P><I>Bracken</I>") ||
		!strings.HasPrefix(DescriptionText(a.Description), "Bracken begins with a letter") {
		t.Fatal("raw and displayed descriptions must stay distinct")
	}
	guest := open("guest")
	if guest.shelf.Download || guest.shelf.Metadata || guest.shelf.Admin || guest.shelf.Upload || guest.Manage("metadata", b.ID, "{}", "", 0) != denied {
		t.Fatal("guest capabilities")
	}
	if _, err := guest.OpenTools("/upload"); err != denied {
		t.Fatal("guest upload")
	}
	if _, err := guest.Section(b.ID, 0); err != denied {
		t.Fatal("guest section", err)
	}
	if _, err := guest.Audio(a.ID, a.Generation, 0, 0, 14); err != nil {
		t.Fatal("guest audio", err)
	}
	if _, err := c.Activity("", ""); err != nil {
		t.Fatal(err)
	}
	id := b.Contributors[0].ID
	if v, err := c.Biography(id); v == "" || err != nil {
		t.Fatal("profile", err)
	}
	if v, err := c.Portrait(id); len(v) == 0 || err != nil {
		t.Fatal("portrait", err)
	}
	for _, path := range []string{"/settings", "/admin", "/activity", "/epub", "/themes", "/convert/" + a.ID, "/edit/" + b.ID, "/covers/" + b.ID, "/portraits/" + id} {
		_, err := c.OpenTools(path)
		check(err)
		if _, err = c.Management(path, "", ""); err != nil {
			t.Fatal(path, err)
		}
		if path == "/settings" {
			submitted := false
			for handle, a := range c.tools.actions {
				if a.ID == "preferences" {
					raw, err := c.Management(path, handle, "{}")
					check(err)
					var reply panel
					check(json.Unmarshal([]byte(raw), &reply))
					if !reply.Changed {
						t.Fatal("settings not saved")
					}
					submitted = true
					break
				}
			}
			if !submitted {
				t.Fatal("missing preferences")
			}
		}
		check(c.CloseTools())
		check(c.Reload())
	}
	check(c.Manage("create", "", "Reading "+uuid(), a.ID, 0))
	col := c.shelf.Collections[len(c.shelf.Collections)-1]
	if len(col.Items) != 1 {
		t.Fatal("add on create")
	}
	check(c.Manage("rename", col.ID, "Renamed "+uuid(), "", col.Revision))
	next := func() collection {
		for _, v := range c.shelf.Collections {
			if v.ID == col.ID {
				return v
			}
		}
		t.Fatal("missing collection")
		return collection{}
	}
	check(c.Manage("add", col.ID, "", b.ID, next().Revision))
	check(c.Reload())
	if len(next().Items) != 2 {
		t.Fatal("stored membership")
	}
	check(c.Manage("remove", col.ID, "", a.Pair, next().Revision))
	check(c.Manage("delete", col.ID, "", "", next().Revision))
	check(c.Change(b.ID, "bookmark", "Line", 0, 0, 1))
	row := func() edition { v, _ := c.item(b.ID); return v }
	key := row().Bookmarks[len(row().Bookmarks)-1].ID
	check(c.Manage("bookmarkNote", b.ID, key, "  Revised  ", row().BookmarksRevision))
	check(c.Reload())
	found := false
	for _, m := range row().Bookmarks {
		if m.ID == key && m.Label == "Revised" {
			found = true
		}
	}
	if !found {
		t.Fatal("stored note")
	}
	check(c.Manage("removeBookmark", b.ID, key, "", row().BookmarksRevision))
	if row().Removed == nil || row().Removed.Until == 0 {
		t.Fatal("undo deadline")
	}
	check(c.Manage("restoreBookmark", b.ID, key, "", row().BookmarksRevision))
	check(c.Change(b.ID, "unbookmark", key, 0, 0, 0))
	check(c.Manage("metadata", b.ID, `{"series":"Wild fruit","number":"3.5"}`, "", row().MetadataRevision))
	if row().Number != "3.5" {
		t.Fatal("sequence", row().Number)
	}
	check(c.Manage("metadata", b.ID, encode(fields{"number": b.Number}), "", row().MetadataRevision))
	for _, v := range []string{"true", "false"} {
		check(c.Manage("finishPreference", "", v, "", c.shelf.FinishRevision))
	}
	getPref := func() preferences {
		v, err := c.Reading()
		check(err)
		var p preferences
		check(json.Unmarshal([]byte(v), &p))
		return p
	}
	p := getPref()
	other := open("reader")
	beforeConflict, _ := other.item(a.ID)
	check(c.SaveReading(p.Revision, "apart", !p.Highlight))
	if err := other.SaveReading(p.Revision, "together", p.Highlight); err == nil || other.NeedsReload() {
		t.Fatal("missing preference reconciliation", err)
	}
	current, _ := c.item(a.ID)
	fresh, _ := other.item(a.ID)
	if fresh.FollowRevision == beforeConflict.FollowRevision || fresh.FollowRevision != current.FollowRevision || fresh.Follow != current.Follow {
		t.Fatal("stale follow revision")
	}
	check(other.Playback(a.ID, fresh.Timeline, 8, ""))
	check(c.Reload())
	p2 := getPref()
	if p.Highlight == p2.Highlight || p2.Follow != "apart" {
		t.Fatal("preference receipt")
	}
	check(c.SaveReading(p2.Revision, p.Follow, p.Highlight))
	for _, v := range []string{"finish", "unfinished", "reset"} {
		check(c.Manage(v, b.ID, "", "", 0))
		if row().Place.Finished != (v == "finish") {
			t.Fatal("wrong state", v)
		}
	}
	for _, v := range []string{"finishBoth", "resetBoth"} {
		check(c.Manage(v, a.ID, "", "", 0))
		for _, id := range []string{a.ID, a.Pair} {
			b, _ := c.item(id)
			if b.Place.Finished != (v == "finishBoth") {
				t.Fatal("pair", v)
			}
		}
	}
	check(c.Change(a.ID, "follow", "ask", 0, 0, 0))
	check(c.Manage("finishPreference", "", "true", "", c.shelf.FinishRevision))
	for _, manual := range []bool{true, false} {
		check(c.Manage("resetBoth", a.ID, "", "", 0))
		check(c.Change(a.ID, "place", "", 9, 0, 0))
		check(c.StartAlong(a.Pair, false))
		check(c.StartAlong(a.Pair, true))
		check(c.Reload()) // no cached cue map at EOF
		playing, _ := c.item(a.ID)
		if !playing.Tied || playing.Place.Seconds != 9 {
			t.Fatal("no tie at selected passage")
		}
		if manual {
			check(c.Manage("finish", a.ID, "", "", 0))
		} else {
			check(c.Playback(a.ID, playing.Timeline, playing.duration(), "finished"))
		}
		paired, _ := c.item(a.Pair)
		if !paired.Place.Finished {
			t.Fatal("aligned audio finish missed paired text", manual)
		}
	}
	check(c.Manage("finishPreference", "", "false", "", c.shelf.FinishRevision))
	check(c.Manage("resetBoth", a.ID, "", "", 0))
	check(c.Change(a.ID, "follow", "apart", 0, 0, 0))
	if c.CanFollow(a.Pair) || c.StartAlong(a.Pair, false) == nil {
		t.Fatal("separate positions")
	}
	check(c.Change(a.ID, "follow", "ask", 0, 0, 0))
	check(c.Change(a.ID, "place", "", 70, 0, 0))
	before, _ := c.item(a.Pair)
	if c.StartAlong(a.Pair, false) == nil {
		t.Fatal("unexpected gap match")
	}
	after, _ := c.item(a.Pair)
	if before.Place.Revision != after.Place.Revision {
		t.Fatal("moved text in gap")
	}
	check(c.Change(a.ID, "place", "consent", 9, 0, 0))
}
