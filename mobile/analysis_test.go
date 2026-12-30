package mobile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnalysisActionCancellation(t *testing.T) {
	for _, tc := range []struct {
		name, state      string
		manager, private bool
		canCancel        *bool
		allow            bool
	}{
		{"requester", "requested", false, false, new(true), true},
		{"queued", "queued", false, false, new(true), true},
		{"running", "running", false, false, new(true), true},
		{"paused", "paused", false, false, new(true), true},
		{"other reader", "running", false, false, new(false), false},
		{"manager explicitly denied", "queued", true, false, new(false), false},
		{"legacy reader", "requested", false, false, nil, false},
		{"legacy manager", "paused", true, false, nil, true},
		{"private reader", "requested", false, true, new(true), false},
		{"private manager", "running", true, true, new(true), true},
		{"complete", "complete", true, false, new(true), false},
		{"failed", "failed", true, false, new(true), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := edition{ID: "e", Pair: "a", Generation: "genE", PairRevision: 4, Kind: "epub", MapID: "current",
				Place: place{Revision: 90}, Analysis: &job{ID: "work", Revision: 12, State: tc.state, CanCancel: tc.canCancel}}
			actions := 0
			c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
				switch path {
				case "items/e":
					return ok(encode(item))
				case "change":
					var req fields
					if json.Unmarshal([]byte(body), &req) != nil || req["job"] != "work" || req["base"] != float64(12) || req["action"] != "cancel" {
						t.Fatal(body)
					}
					actions++
					item.Analysis = &job{ID: "work", Revision: 13, State: "canceled", CanCancel: new(false)}
					return ok(`{"revision":13}`)
				}
				t.Fatal(path)
				return nil, invalid
			})
			testShelf(c)
			c.shelf.Analyze = tc.manager
			e, a := c.shelf.find("e"), c.shelf.find("a")
			e.Analysis, a.Analysis = item.Analysis, item.Analysis
			e.MapID, a.MapID = item.MapID, item.MapID
			if tc.private {
				a.Visibility = "private"
			}
			if tc.canCancel == nil && strings.Contains(c.View(), "CanCancel") || tc.canCancel != nil &&
				!strings.Contains(c.View(), `"CanCancel":`+encode(*tc.canCancel)) {
				t.Fatal("lost tri-state permission", c.View())
			}
			err := c.AnalysisAction("e", "cancel", "work", 12)
			if (err == nil) != tc.allow || (actions == 1) != tc.allow || e.Place.Revision != 0 || e.MapID != "current" {
				t.Fatal("wrong permission or changed reading position", err, actions)
			}
			if tc.allow && (e.Analysis.State != "canceled" || a.Analysis.Revision != 13) {
				t.Fatal("stale pair after cancellation")
			}
			if !tc.allow && c.Change("e", "analysis", "cancel", 0, 0, 0) == nil {
				t.Fatal("generic change ignored cancellation restrictions")
			}
		})
	}
}

func TestAnalysisActionRefusesStaleActivity(t *testing.T) {
	for _, change := range []string{"activityID", "activityRevision", "newJob", "newRevision", "stopped", "access", "replacement"} {
		t.Run(change, func(t *testing.T) {
			id, revision := "selected", int64(5)
			fresh := edition{ID: "a", Pair: "e", Generation: "genA", Kind: "audio",
				Analysis: &job{ID: id, Revision: revision, State: "running", CanCancel: new(true)}}
			c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
				if path != "items/a" {
					t.Fatal("stale activity acted on current job", path)
				}
				return ok(encode(fresh))
			})
			testShelf(c)
			c.shelf.find("a").Analysis = &job{ID: id, Revision: revision, State: "running", CanCancel: new(true)}
			switch change {
			case "activityID":
				id = "old"
			case "activityRevision":
				revision--
			case "newJob":
				fresh.Analysis.ID = "new"
			case "newRevision":
				fresh.Analysis.Revision++
			case "stopped":
				fresh.Analysis.State = "complete"
			case "access":
				fresh.Analysis.CanCancel = new(false)
			case "replacement":
				fresh.Generation = "new"
			}
			if err := c.AnalysisAction("a", "cancel", id, revision); err == nil || c.NeedsReload() {
				t.Fatal("stale activity changed a job or blocked playback", err)
			}
		})
	}
}

func TestAnalysisStateTransitions(t *testing.T) {
	var absent *job
	if !absent.accepts("start") || absent.accepts("cancel") ||
		!(&job{State: "requested"}).accepts("approve") || !(&job{State: "queued"}).accepts("pause") ||
		!(&job{State: "paused"}).accepts("resume") || !(&job{State: "failed"}).accepts("retry") ||
		(&job{State: "failed", Cause: "mismatch"}).accepts("retry") || !(&job{State: "complete"}).accepts("again") {
		t.Fatal("invalid job transitions")
	}
}

func TestAlongChoicesVerifySavedPassages(t *testing.T) {
	c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
		t.Fatal("preview unexpectedly submitted a change", path)
		return nil, invalid
	})
	testShelf(c)
	e, a := c.shelf.find("e"), c.shelf.find("a")
	e.Follow, a.Follow = "ask", "ask"
	c.active = &cueMap{ID: "m", Audio: "a", validated: map[int]bool{0: true},
		Anchors: [][4]int64{{0, 0, 0, 0}, {10000, 1, 0, 1}, {15000, 2, 0, 2}, {60000, 3, 0, 3}}, Gaps: [][2]int64{{11000, 15000}}}
	check := func(want int) {
		t.Helper()
		if got := c.AlongChoices("e"); got != want {
			t.Fatal("unexpected match choices", want, got)
		}
	}
	check(0)
	a.Place.Seconds = 10
	check(2)
	e.Place.Paragraph = 2
	check(3)
	e.Analysis = &job{State: "running"}
	check(3)
	e.Place.Paragraph = 1
	check(4)
	a.Place.Seconds = 12
	check(1)
	e.Place.Paragraph = 3
	check(0)
	e.Place.Paragraph = 8
	check(0)
	a.Place.Seconds = 10
	check(2)
	a.Place.Finished = true
	check(0)
	a.Place.Finished = false
	a.Place.Seconds = 60
	check(0)
	a.Place.Seconds, e.Place.Paragraph = 10, 2
	a.Tied, e.Tied = true, true
	check(0)
	a.Tied, e.Tied = false, false
	e.Follow, a.Follow = "apart", "apart"
	check(0)
	e.Follow, a.Follow = "together", "together"
	check(3)
}
