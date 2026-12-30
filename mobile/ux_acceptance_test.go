package mobile

import (
	"encoding/json"
	"os"
	"testing"
)

// Use only scripts/fixture.py --library on loopback. Read back from a new
// catalog after each command so that local UI projections cannot mask errors.
func openUXFixture(t *testing.T, name string) *Client {
	t.Helper()
	if os.Getenv("PAGEHOUND_UX_FIXTURE") != "1" {
		t.Skip("requires the disposable UX server")
	}
	c, err := Connect("127.0.0.1:29432", name, "synthetic-fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	return c
}

func bracken(t *testing.T, c *Client) (edition, edition) {
	t.Helper()
	for _, b := range c.shelf.Items {
		if b.Title == "Bracken" && b.Kind == "epub" {
			if a, ok := c.item(b.Pair); ok && a.Pair == b.ID {
				return b, a
			}
		}
	}
	t.Fatal("missing paired fixture")
	return edition{}, edition{}
}

func TestIsolatedProgress(t *testing.T) {
	c := openUXFixture(t, "reader")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	e, a := bracken(t, c)
	if !e.ProgressActionsV1 || !a.ProgressActionsV1 {
		t.Fatal("missing item capabilities")
	}
	send := func(client *Client, id, action string, both bool) {
		t.Helper()
		b, _ := client.item(id)
		other, _ := client.item(b.Pair)
		check(client.Progress(id, action, both, b.Generation, b.PairRevision, b.Place.Revision, other.Place.Revision, other.Generation))
		if !client.Offline() {
			check(client.Reload())
		}
	}
	_, err := c.Section(e.ID, 0)
	check(err)
	check(c.Change(e.ID, "bookmark", "The gate", 0, 0, 1))
	check(c.Change(a.ID, "bookmark", "The shore", 7, 0, 0))
	for _, mode := range []string{"ask", "together", "apart"} {
		check(c.Change(e.ID, "follow", mode, 0, 0, 0))
		check(c.Change(e.ID, "place", "", 0, 0, 2))
		check(c.Change(a.ID, "place", "", 9.25, 0, 0))
		e, a = bracken(t, c)
		if e.Place.Paragraph != 2 || a.Place.Seconds != 9.25 {
			t.Fatalf("fixture lost place (%s)", mode)
		}
		for _, b := range []edition{e, a} {
			send(c, b.ID, "finish", false)
			got, peer := bracken(t, c)
			if b.Kind == "audio" {
				got, peer = peer, got
			}
			if !got.Place.Finished || !got.Place.Manual || peer.Place.Finished || got.Place.Seconds != b.Place.Seconds || got.Place.Paragraph != b.Place.Paragraph || !sameAnchor(got.Place.Anchor, b.Place.Anchor) {
				t.Fatalf("manual finish changed the place (%s, %s)", mode, b.Kind)
			}
			send(c, b.ID, "unfinished", false)
			first, second := bracken(t, c)
			if first.Place.Finished || second.Place.Finished || first.Place.Manual || second.Place.Manual || first.Place.Paragraph != 2 || second.Place.Seconds != 9.25 {
				t.Fatalf("unfinished moved place (%s, %s)", mode, b.Kind)
			}
		}
	}
	send(c, e.ID, "reset", false)
	e, a = bracken(t, c)
	if e.Place.Paragraph != 0 || a.Place.Seconds != 9.25 || len(e.Bookmarks) == 0 || len(a.Bookmarks) == 0 {
		t.Fatal("single reset")
	}
	send(c, a.ID, "finish", false)
	send(c, a.ID, "finish", true)
	e, a = bracken(t, c)
	if !e.Place.Manual || !a.Place.Manual {
		t.Fatal("paired finish with unchanged primary")
	}
	send(c, e.ID, "reset", true)
	e, a = bracken(t, c)
	if e.Place.Finished || a.Place.Finished || a.Place.Seconds != 0 || len(e.Bookmarks) == 0 || len(a.Bookmarks) == 0 {
		t.Fatal("paired reset")
	}
	check(c.Playback(a.ID, a.Timeline, a.duration(), "finished"))
	send(c, a.ID, "unfinished", false)
	_, a = bracken(t, c)
	if a.Place.Finished || !a.replayFromStart() {
		t.Fatal("reopen after natural end")
	}
	check(c.Playback(a.ID, a.Timeline, a.duration()-9, "finished"))
	send(c, a.ID, "unfinished", false)
	_, a = bracken(t, c)
	if a.Place.Finished || !a.replayFromStart() {
		t.Fatal("end window changed when marked unfinished")
	}
	end := a.Place.Seconds
	send(c, a.ID, "finish", false)
	_, a = bracken(t, c)
	if !a.Place.Manual || a.Place.Seconds != end || !a.replayFromStart() {
		t.Fatal("manual status changed natural replay or position")
	}
	send(c, e.ID, "reset", true)
	check(c.Change(e.ID, "follow", "ask", 0, 0, 0))
	check(c.Change(a.ID, "place", "consent", 9, 0, 0))

	dir := t.TempDir()
	check(c.EnableDownloads(dir))
	for _, id := range []string{e.ID, a.ID} {
		check(c.Download(id, true))
	}
	pump(t, c, false, false, false)
	c.Close()
	local, err := OpenDownloads(dir)
	check(err)
	defer local.Close()
	check(local.Change(a.ID, "place", "", 18.5, 0, 0))
	send(local, a.ID, "finish", false)
	local.Close()
	restored, err := OpenDownloads(dir)
	check(err)
	defer restored.Close()
	_, a = bracken(t, restored)
	if !a.Place.Manual || a.Place.Seconds != 18.5 {
		t.Fatal("lost pending finish on reopen")
	}
	restored.Close()
	c = openUXFixture(t, "reader")
	check(c.EnableDownloads(dir))
	check(c.ResolveDownload(a.ID, "device", reviewFor(c, a.ID)))
	check(c.Reload())
	e, a = bracken(t, c)
	if !a.Place.Manual || a.Place.Seconds != 18.5 || e.Place.Finished || UnsyncedCount(dir) != 0 {
		t.Fatal("offline finish replay")
	}
	send(c, a.ID, "unfinished", false)
	check(c.Change(a.ID, "place", "consent", 9, 0, 0))
	for _, b := range []edition{e, a} {
		check(c.Change(b.ID, "unbookmark", b.Bookmarks[len(b.Bookmarks)-1].ID, 0, 0, 0))
	}
}

func TestIsolatedAnalysisRoles(t *testing.T) {
	requester := openUXFixture(t, "requester")
	peer := openUXFixture(t, "observer")
	manager := openUXFixture(t, "reader")
	e, a := bracken(t, requester)
	if requester.shelf.Analyze || peer.shelf.Analyze || !manager.shelf.Analyze {
		t.Fatal("fixture roles")
	}
	start := func() {
		t.Helper()
		_, current := bracken(t, requester)
		j := current.Analysis
		action := "again"
		if j == nil {
			j = &job{}
			action = "start"
		}
		if err := requester.AnalysisAction(a.ID, action, j.ID, j.Revision); err != nil {
			t.Fatal(err)
		}
	}
	inspect := func(c *Client, allowed bool) *job {
		t.Helper()
		if err := c.Reload(); err != nil {
			t.Fatal(err)
		}
		_, current := bracken(t, c)
		j := current.Analysis
		if j == nil || j.State != "requested" || j.CanCancel == nil || *j.CanCancel != allowed {
			t.Fatalf("unexpected job for cancellation=%t: %+v", allowed, j)
		}
		raw, err := c.Activity()
		var rows []activity
		if err != nil || json.Unmarshal([]byte(raw), &rows) != nil {
			t.Fatal("activity", err)
		}
		for _, row := range rows {
			if row.ID == j.ID && row.Item == a.ID && row.Ebook == e.ID && row.Revision != nil && *row.Revision == j.Revision {
				return j
			}
		}
		t.Fatal("activity disagrees with catalog")
		return nil
	}
	start()
	j := inspect(requester, true)
	inspect(manager, true)
	inspect(peer, false)
	if err := peer.AnalysisAction(a.ID, "cancel", j.ID, j.Revision); err == nil {
		t.Fatal("other reader canceled")
	}
	if err := requester.AnalysisAction(a.ID, "cancel", j.ID, j.Revision); err != nil {
		t.Fatal(err)
	}
	if err := manager.AnalysisAction(a.ID, "cancel", j.ID, j.Revision); err == nil {
		t.Fatal("manager acted on stale job")
	}
	start()
	next := inspect(manager, true)
	if j.ID == next.ID {
		t.Fatal("request reused an old job")
	}
	if err := manager.AnalysisAction(a.ID, "cancel", next.ID, next.Revision); err != nil {
		t.Fatal(err)
	}
}
