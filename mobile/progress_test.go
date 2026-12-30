package mobile

import (
	"encoding/json"
	"strings"
	"testing"
)

func progressPair(c *Client) (*edition, *edition) {
	e, a := c.shelf.find("e"), c.shelf.find("a")
	e.ProgressActionsV1, a.ProgressActionsV1 = true, true
	e.Tracks = []track{{Bytes: 4, SHA256: strings.Repeat("e", 64)}}
	e.Place = place{Revision: 8, Spine: new(3), Paragraph: 21,
		Anchor: json.RawMessage(`{"version":1,"generation":"genE","word":728}`)}
	a.Place = place{Revision: 6, Seconds: 42.375}
	a.PairRevision = 2
	e.Bookmarks, a.Bookmarks = []mark{{ID: "page"}}, []mark{{ID: "time"}}
	return e, a
}

func markProgress(c *Client, id, action string, both bool) error {
	b, _ := c.item(id)
	mate, _ := c.item(b.Pair)
	return c.Progress(b.ID, action, both, b.Generation, b.PairRevision, b.Place.Revision, mate.Place.Revision, mate.Generation)
}

func TestProgressPreservesPositionsAndScope(t *testing.T) {
	for _, mode := range []string{"ask", "apart", "together"} {
		t.Run(mode, func(t *testing.T) {
			var changes []fields
			replies := []string{
				`{"revision":7,"place":{"seconds":42.375,"revision":7,"finished":true,"manual":true}}`,
				`{"revision":9,"place":{"spine":3,"paragraph":21,"anchor":{"generation":"genE","version":1,"word":728},"revision":9,"finished":true,"manual":true}}`,
				`{"revision":8,"place":{"seconds":42.375,"revision":8}}`,
				`{"revision":10,"place":{"spine":3,"paragraph":21,"anchor":{"generation":"genE","version":1,"word":728},"revision":10}}`,
				`{"revision":9,"place":{"seconds":0,"revision":9}}`,
				`{"revision":11,"place":{"spine":0,"revision":11},"otherPlace":{"seconds":0,"revision":10},"otherRevision":10}`,
			}
			c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
				var f fields
				if path != "change" || json.Unmarshal([]byte(body), &f) != nil || f["kind"] != "progress" || f["id"] == "" ||
					f["both"] != (len(changes) == 5) || f["other"] == f["item"] || f["otherGeneration"] == nil ||
					f["finished"] != nil || f["anchor"] != nil || f["seconds"] != nil || f["spine"] != nil || f["mapId"] != nil {
					t.Fatal("unexpected progress command", path, body)
				}
				changes = append(changes, f)
				return ok(replies[len(changes)-1])
			})
			testShelf(c)
			e, a := progressPair(c)
			e.Follow, a.Follow, c.shelf.MarkRead = mode, mode, true
			original := encode(e.Place)
			timeline := a.Timeline
			check := func(id, action string, both bool) {
				t.Helper()
				if err := markProgress(c, id, action, both); err != nil {
					t.Fatalf("%s %s: %v", id, action, err)
				}
			}
			check("a", "finish", false)
			if !a.Place.Finished || !a.Place.Manual || a.Place.Seconds != 42.375 || encode(e.Place) != original ||
				changes[0]["pairRevision"] != float64(2) || changes[0]["base"] != float64(6) ||
				changes[0]["otherBase"] != float64(8) || changes[0]["other"] != "e" || changes[0]["otherGeneration"] != "genE" {
				t.Fatal("lost place or scope", c.View(), changes)
			}
			if err := c.Playback("a", timeline, 70, "finished"); err != nil || len(changes) != 1 {
				t.Fatal("late completion overwrote the status", err)
			}
			check("e", "finish", false)
			if !e.Place.Manual || !e.Place.Finished || e.Place.Paragraph != 21 || *e.Place.Spine != 3 || e.Place.Anchor == nil {
				t.Fatal("lost ebook anchor", c.View())
			}
			check("a", "unfinished", false)
			check("e", "unfinished", false)
			if e.Place.Manual || a.Place.Manual || a.Place.Seconds != 42.375 || e.Place.Paragraph != 21 {
				t.Fatal("unfinished destroyed a place")
			}
			check("a", "reset", false)
			if a.Place.Seconds != 0 || e.Place.Paragraph != 21 {
				t.Fatal("wrong single reset")
			}
			timeline = a.Timeline
			check("e", "reset", true)
			if a.Timeline == timeline || e.Place.Paragraph != 0 || *e.Place.Spine != 0 || a.Place.Seconds != 0 ||
				len(a.Bookmarks) != 1 || len(e.Bookmarks) != 1 {
				t.Fatal("incomplete paired reset")
			}
		})
	}
}

func TestProgressRequiresExactBindingAndSupport(t *testing.T) {
	c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
		t.Fatal("stale progress escaped", path, body)
		return nil, invalid
	})
	testShelf(c)
	e, a := progressPair(c)
	for _, tc := range []struct {
		generation, companion string
		pair, base, other     int64
	}{
		{"old", "genE", 2, 6, 8}, {"genA", "old", 2, 6, 8},
		{"genA", "genE", 3, 6, 8}, {"genA", "genE", 2, 7, 8}, {"genA", "genE", 2, 6, 9},
	} {
		if err := c.Progress("a", "reset", false, tc.generation, tc.pair, tc.base, tc.other, tc.companion); err != conflict {
			t.Fatal("stale binding", tc, err)
		}
	}
	for _, b := range []*edition{e, a} {
		b.ProgressActionsV1 = false
		if err := markProgress(c, "a", "reset", false); err != upgrade {
			t.Fatal("downgraded action", err)
		}
		b.ProgressActionsV1 = true
		b.ListeningHeld = true
		if err := markProgress(c, "a", "reset", true); err != conflict {
			t.Fatal("pending migration", err)
		}
		b.ListeningHeld = false
	}
	if err := markProgress(c, "a", "resetBoth", false); err != invalid {
		t.Fatal("legacy command accepted as new action")
	}
	e.Pair, a.Pair = "", ""
	if err := markProgress(c, "a", "reset", true); err != conflict {
		t.Fatal("reset both accepted on single")
	}
}

func TestProgressLostOrMalformedReceipt(t *testing.T) {
	for _, reply := range []string{
		"", `{"revision":7}`, `{"revision":7,"place":{"revision":6,"seconds":42.375,"finished":true,"manual":true}}`,
		`{"revision":7,"place":{"revision":7,"seconds":70,"finished":true,"manual":true}}`,
		`{"revision":7,"place":{"revision":7,"seconds":42.375,"finished":true,"manual":true},"otherPlace":{"revision":9,"spine":0}}`,
		`{"revision":7,"place":{"revision":7,"seconds":42.375,"finished":true,"manual":true}}`,
	} {
		var first string
		c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
			if first == "" {
				first = body
				return nil, offline
			}
			if path != "change" || first != body {
				t.Fatal("operation changed on retry", body)
			}
			if reply == "" {
				return nil, offline
			}
			return ok(reply)
		})
		testShelf(c)
		_, a := progressPair(c)
		a.Pair = ""
		err := markProgress(c, "a", "finish", false)
		success := strings.HasSuffix(reply, `"manual":true}}`) && strings.Contains(reply, `"revision":7,"seconds":42.375`)
		if (err == nil) != success || a.Place.Finished != success || c.NeedsReload() == success || strings.Contains(first, "other") {
			t.Fatal("invalid progress receipt handling", reply, first, err)
		}
	}
}

func TestNaturalEndAndManualResume(t *testing.T) {
	for _, tc := range []struct {
		duration, seconds float64
		manual, replay    bool
	}{
		{70, 59.999, false, false}, {70, 60, false, true}, {70, 60, true, true},
		{70, 59.999, true, false}, {15, 14.99, true, false}, {15, 15, true, true},
		{70, 70, true, true}, {10, 0.1, false, false}, {10, 10, false, true},
	} {
		a := edition{Tracks: []track{{Seconds: tc.duration}}, Place: place{Seconds: tc.seconds, Manual: tc.manual}}
		if a.replayFromStart() != tc.replay {
			t.Fatal(tc)
		}
	}
	c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
		switch {
		case strings.Contains(body, `"kind":"place"`):
			if !strings.Contains(body, `"finished":true`) || !strings.Contains(body, `"mapId":"m"`) {
				t.Fatal("natural completion lost its existing behavior")
			}
			return ok(`{"revision":7,"place":{"seconds":70,"revision":7,"finished":true}}`)
		case strings.Contains(body, `"action":"finish"`):
			return ok(`{"revision":7,"place":{"seconds":70,"revision":7,"finished":true},"otherRevision":9,"otherPlace":{"spine":3,"paragraph":21,"revision":9,"manual":true,"finished":true,"anchor":{"version":1,"generation":"genE","word":728}}}`)
		}
		return ok(`{"revision":8,"place":{"seconds":70,"revision":8}}`)
	})
	testShelf(c)
	e, a := progressPair(c)
	if err := c.Playback("a", a.Timeline, 70, "finished"); err != nil || a.Place.Manual || !a.Place.Finished {
		t.Fatal("natural completion", err)
	}
	if err := markProgress(c, "a", "finish", true); err != nil || a.Place.Manual || !e.Place.Manual {
		t.Fatal("paired mark changed existing natural completion", err)
	}
	if err := markProgress(c, "a", "unfinished", false); err != nil || a.Place.Finished || !a.replayFromStart() {
		t.Fatal("reopened at EOF", err)
	}
}

func TestLegacyResetRequiresTheConfirmedScope(t *testing.T) {
	for _, paired := range []bool{true, false} {
		calls := 0
		c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
			if path == "catalog" {
				return ok("{" + account + `,"snapshot":"after","items":[]}`)
			}
			var f fields
			if path != "change" || json.Unmarshal([]byte(body), &f) != nil || f["kind"] != "place" ||
				(f["action"] == "reset") != paired || (f["otherGeneration"] != nil) != paired ||
				f["seconds"] != float64(0) {
				t.Fatal("wrong legacy command", path, body)
			}
			calls++
			return ok(`{"revision":9}`)
		})
		testShelf(c)
		action := "reset"
		if paired {
			if err := c.ManageScoped("reset", "a", "", "", 0, "", ""); err != conflict || calls != 0 {
				t.Fatal("paired reset was not confirmed", err)
			}
			action = "resetBoth"
		} else {
			c.shelf.find("a").Pair = ""
			c.shelf.find("e").Pair = ""
		}
		if err := c.ManageScoped(action, "a", "", "", 0, "", ""); err != nil || calls != 1 {
			t.Fatal("legacy action", err)
		}
	}
}

func TestProgressDowngradeWhilePolling(t *testing.T) {
	c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
		if path != "items/a" {
			t.Fatal("progress reached older server", path)
		}
		return ok(`{"id":"a","generation":"genA","pair":"e","pairRevision":2,"mapId":"m"}`)
	})
	dir := saveProgressPair(t, c)
	if err := c.Poll("a"); err != nil || markProgress(c, "e", "reset", false) != upgrade {
		t.Fatal("missing item capability ignored", err)
	}
	local := openProgressPair(t, dir)
	if err := markProgress(local, "e", "reset", false); err != upgrade || UnsyncedCount(dir) != 0 {
		t.Fatal("capability survived in downloads", err)
	}
}
