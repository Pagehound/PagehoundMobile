package mobile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func saveProgressPair(t *testing.T, c *Client) string {
	t.Helper()
	dir := t.TempDir()
	s := savedPair(t, c, dir)
	e, a := progressPair(c)
	for _, b := range []*edition{e, a} {
		s.Books[b.ID] = snapshot(*b, c.shelf.find(b.Pair), s.Books[b.ID].Size)
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func openProgressPair(t *testing.T, dir string) *Client {
	t.Helper()
	local, err := OpenDownloads(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(local.Close)
	return local
}

func progressCatalog(e, a edition) string {
	return "{" + account + `,"snapshot":"current","download":true,"items":` + encode([]edition{e, a}) + "}"
}

func TestOfflineProgressReplaysDrainedPositionsBeforeMark(t *testing.T) {
	var e, a edition
	var sent []string
	c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
		if path == "catalog" {
			return ok(progressCatalog(e, a))
		}
		var f fields
		if path != "change" || json.Unmarshal([]byte(body), &f) != nil {
			t.Fatal(path)
		}
		sent = append(sent, body)
		switch len(sent) {
		case 1:
			if f["kind"] != "place" || f["item"] != "e" || f["finished"] != false || f["base"] != float64(8) ||
				f["paragraph"] != float64(7) || f["anchor"] == nil {
				t.Fatal("lost offline anchor", body)
			}
			e.Place = place{Revision: 9, Spine: new(0), Paragraph: 7, Anchor: json.RawMessage(encode(f["anchor"]))}
			return ok(encode(receipt{Revision: 9, Place: &e.Place}))
		case 2:
			if f["kind"] != "place" || f["item"] != "a" || f["finished"] != false || f["otherBase"] != float64(9) || f["seconds"] != 31.75 {
				t.Fatal("lost drained playhead", body)
			}
			a.Place = place{Revision: 7, Seconds: 31.75}
			return ok(encode(receipt{Revision: 7, Place: &a.Place}))
		case 3:
			if f["kind"] != "progress" || f["action"] != "finish" || f["both"] != true || f["item"] != "e" ||
				f["base"] != float64(9) || f["otherBase"] != float64(7) || f["seconds"] != nil || f["anchor"] != nil {
				t.Fatal("status changed the saved places", body)
			}
			for _, b := range []*edition{&e, &a} {
				b.Place.Finished, b.Place.Manual = true, true
				b.Place.Revision++
			}
			return ok(encode(receipt{Revision: 10, Place: &e.Place, OtherRevision: 8, OtherPlace: &a.Place}))
		}
		t.Fatal("duplicate submission")
		return nil, invalid
	})
	dir := saveProgressPair(t, c)
	e, a = *c.shelf.find("e"), *c.shelf.find("a")
	local := openProgressPair(t, dir)
	local.active = &cueMap{ID: "m", Anchors: [][4]int64{{1000, 90, 0, 7}}, validated: map[int]bool{0: true}}
	if err := local.Change("e", "place", "", 0, 0, 7); err != nil {
		t.Fatal(err)
	}
	if err := local.Playback("a", 1, 31.75, ""); err != nil {
		t.Fatal(err)
	}
	if err := markProgress(local, "e", "finish", true); err != nil {
		t.Fatal(err)
	}
	if err := local.Playback("a", 1, 70, "finished"); err != nil || UnsyncedCount(dir) != 1 {
		t.Fatal("stale player callback", err)
	}
	local.Close()
	reopen := openProgressPair(t, dir)
	text, audio := reopen.shelf.find("e").Place, reopen.shelf.find("a").Place
	if !text.Manual || text.Paragraph != 7 || !strings.Contains(string(text.Anchor), `"word":90`) ||
		!audio.Manual || audio.Seconds != 31.75 {
		t.Fatal("wrong projected places", reopen.View())
	}
	reopen.Close()
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveDownload("e", "device", reviewFor(c, "e")); err != nil || UnsyncedCount(dir) != 0 || len(sent) != 3 {
		t.Fatal("failed to synchronize both editions", err, sent)
	}
	if !samePosition("epub", c.shelf.find("e").Place, text) || !samePosition("audio", c.shelf.find("a").Place, audio) {
		t.Fatal("post-sync positions diverged")
	}
}

func TestOfflineProgressHeldAcrossDowngradeAndChangedReferences(t *testing.T) {
	for _, change := range []string{"downgrade", "downgradeMate", "pair", "generation", "base", "otherBase", "audience", "held"} {
		t.Run(change, func(t *testing.T) {
			c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
				t.Fatal("incompatible command reached server", path)
				return nil, invalid
			})
			dir := saveProgressPair(t, c)
			local := openProgressPair(t, dir)
			if err := markProgress(local, "a", "reset", false); err != nil {
				t.Fatal(err)
			}
			if local.shelf.find("a").Place.Seconds != 0 || local.shelf.find("e").Place.Paragraph != 21 {
				t.Fatal("scope widened offline")
			}
			local.Close()
			if err := c.EnableDownloads(dir); err != nil {
				t.Fatal(err)
			}
			first := reviewFor(c, "a")
			a, e := c.shelf.find("a"), c.shelf.find("e")
			switch change {
			case "downgrade":
				a.ProgressActionsV1 = false
			case "downgradeMate":
				e.ProgressActionsV1 = false
			case "pair":
				a.PairRevision++
			case "generation":
				e.Generation = "new"
			case "base":
				a.Place.Revision++
			case "otherBase":
				e.Place.Revision++
			case "audience":
				e.AudienceRevision++
			case "held":
				e.MigrationHeld = true
			}
			next := reviewFor(c, "a")
			if first == "" || first == next || !strings.Contains(c.Downloads(""), `"Held":true`) {
				t.Fatal("review token did not change", c.Downloads(""))
			}
			if c.ResolveDownload("a", "device", first) == nil || c.ResolveDownload("a", "device", next) != conflict ||
				c.ResolveDownload("a", "retry", next) != conflict || UnsyncedCount(dir) != 1 {
				t.Fatal("held reset was submitted or lost")
			}
		})
	}
}

func TestOfflineProgressExactRetry(t *testing.T) {
	var e, a edition
	var first string
	c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
		if path == "catalog" {
			return ok(progressCatalog(e, a))
		}
		if path != "change" || !strings.Contains(body, `"kind":"progress"`) || !strings.Contains(body, `"both":false`) {
			t.Fatal("changed operation", path, body)
		}
		if first == "" {
			first = body
			a.Place.Revision, a.Place.Manual, a.Place.Finished = 7, true, true
			return nil, offline
		}
		if body != first {
			t.Fatal("retried with a new identity or base")
		}
		return ok(encode(receipt{Revision: 7, Place: &a.Place}))
	})
	dir := saveProgressPair(t, c)
	e, a = *c.shelf.find("e"), *c.shelf.find("a")
	local := openProgressPair(t, dir)
	if err := markProgress(local, "a", "finish", false); err != nil {
		t.Fatal(err)
	}
	local.Close()
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveDownload("a", "device", reviewFor(c, "a")); err == nil || first == "" || UnsyncedCount(dir) != 1 {
		t.Fatal("unconfirmed request disappeared")
	}
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	c.shelf.find("e").ProgressActionsV1 = false
	if c.ResolveDownload("a", "retry", reviewFor(c, "a")) != conflict {
		t.Fatal("replayed on older server")
	}
	c.shelf.find("e").ProgressActionsV1 = true
	if err := c.ResolveDownload("a", "retry", reviewFor(c, "a")); err != nil || UnsyncedCount(dir) != 0 {
		t.Fatal("receipt did not resolve", err)
	}
}

func TestOfflineResetBothAndSubsequentPlayback(t *testing.T) {
	var e, a edition
	sent := 0
	c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
		if path == "catalog" {
			return ok(progressCatalog(e, a))
		}
		if path != "change" {
			t.Fatal(path)
		}
		sent++
		if sent == 1 {
			if !strings.Contains(body, `"both":true`) || !strings.Contains(body, `"action":"reset"`) {
				t.Fatal(body)
			}
			e.Place, a.Place = place{Revision: 9, Spine: new(0)}, place{Revision: 7}
			return ok(encode(receipt{Revision: 9, Place: &e.Place, OtherRevision: 7, OtherPlace: &a.Place}))
		}
		if !strings.Contains(body, `"seconds":13`) || !strings.Contains(body, `"base":7`) || !strings.Contains(body, `"otherBase":9`) {
			t.Fatal(body)
		}
		a.Place = place{Revision: 8, Seconds: 13}
		return ok(encode(receipt{Revision: 8, Place: &a.Place}))
	})
	dir := saveProgressPair(t, c)
	e, a = *c.shelf.find("e"), *c.shelf.find("a")
	local := openProgressPair(t, dir)
	if err := local.Playback("a", 1, 50, ""); err != nil {
		t.Fatal(err)
	}
	if err := markProgress(local, "e", "reset", true); err != nil {
		t.Fatal(err)
	}
	local.Close()
	reopen := openProgressPair(t, dir)
	if reopen.shelf.find("a").Place.Seconds != 0 || reopen.shelf.find("e").Place.Paragraph != 0 {
		t.Fatal("partial offline reset")
	}
	if err := reopen.Playback("a", 1, 13, ""); err != nil {
		t.Fatal(err)
	}
	reopen.Close()
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveDownload("a", "device", reviewFor(c, "a")); err != conflict || sent != 0 {
		t.Fatal("replayed out of order", err)
	}
	for _, id := range []string{"e", "a"} {
		if err := c.ResolveDownload(id, "device", reviewFor(c, id)); err != nil {
			t.Fatal(err)
		}
	}
	if sent != 2 || UnsyncedCount(dir) != 0 || c.shelf.find("a").Place.Seconds != 13 {
		t.Fatal("lost the place after reset")
	}
}

func TestOfflineProgressRequiresDurableCompletePair(t *testing.T) {
	c := testClient(t, nil)
	dir := saveProgressPair(t, c)
	local := openProgressPair(t, dir)
	s := local.cache.Load()
	path := filepath.Join(s.root, "index.new")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := markProgress(local, "a", "reset", true); err != storageError || local.shelf.find("a").Place.Seconds != 42.375 ||
		local.shelf.find("e").Place.Paragraph != 21 || len(s.Pending) != 0 {
		t.Fatal("published partial save", err)
	}
	local.Close()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(s.path("e")); err != nil {
		t.Fatal(err)
	}
	single := openProgressPair(t, dir)
	if single.shelf.find("a").ProgressActionsV1 || markProgress(single, "a", "reset", false) == nil {
		t.Fatal("offered a scoped action for a hidden companion")
	}
}

func TestProgressReceiptSurvivesFailedCatalogRefresh(t *testing.T) {
	c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
		if path == "change" {
			return ok(`{"revision":7,"place":{"revision":7,"seconds":42.375,"finished":true,"manual":true}}`)
		}
		return nil, offline
	})
	dir := saveProgressPair(t, c)
	local := openProgressPair(t, dir)
	if err := markProgress(local, "a", "finish", false); err != nil {
		t.Fatal(err)
	}
	local.Close()
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveDownload("a", "device", reviewFor(c, "a")); err == nil || !c.NeedsReload() || UnsyncedCount(dir) != 0 {
		t.Fatal("expected refresh failure after receipt", err)
	}
	reopen := openProgressPair(t, dir)
	if p := reopen.shelf.find("a").Place; !p.Manual || !p.Finished || p.Seconds != 42.375 || p.Revision != 7 {
		t.Fatal("old place resurrected", p)
	}
}

func TestOfflineFreshPlaceSupersedesStatus(t *testing.T) {
	c := testClient(t, nil)
	dir := saveProgressPair(t, c)
	local := openProgressPair(t, dir)
	if err := markProgress(local, "e", "finish", false); err != nil {
		t.Fatal(err)
	}
	if err := local.Change("e", "place", "", 0, 3, 22); err != nil {
		t.Fatal(err)
	}
	local.Close()
	reopen := openProgressPair(t, dir)
	if p := reopen.shelf.find("e").Place; p.Finished || p.Manual || p.Paragraph != 22 || reopen.cache.Load().Pending["e"].Progress != nil {
		t.Fatal("an obsolete marker survived", p)
	}
}

func TestDiscardHeldResetKeepsLaterMovement(t *testing.T) {
	var catalog string
	c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
		if path != "catalog" {
			t.Fatal("held edit reached server", path)
		}
		return ok(catalog)
	})
	dir := saveProgressPair(t, c)
	local := openProgressPair(t, dir)
	if err := markProgress(local, "a", "reset", false); err != nil {
		t.Fatal(err)
	}
	if err := local.Playback("a", local.shelf.find("a").Timeline, 20, ""); err != nil {
		t.Fatal(err)
	}
	local.Close()
	a, e := c.shelf.find("a"), c.shelf.find("e")
	a.ProgressActionsV1, e.ProgressActionsV1 = false, false
	catalog = progressCatalog(*e, *a)
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveDownload("a", "server", reviewFor(c, "a")); err != nil {
		t.Fatal(err)
	}
	if p := c.cache.Load().Pending["a"]; p.Progress != nil || p.Later || p.Device.Seconds != 20 || p.Request != "" {
		t.Fatal("later movement discarded with incompatible reset", p)
	}
}

func stagedStatus(t *testing.T, c *Client, action string, both, later bool) string {
	t.Helper()
	dir := saveProgressPair(t, c)
	local := openProgressPair(t, dir)
	local.active = &cueMap{ID: "m", Anchors: [][4]int64{{1000, 900, 0, 49}}, validated: map[int]bool{0: true}}
	value := ""
	if action == "unfinished" {
		value = "finished"
	}
	if err := local.Change("e", "place", value, 0, 0, 49); err != nil {
		t.Fatal(err)
	}
	if both {
		if err := local.Playback("a", 1, 31.75, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := markProgress(local, "e", action, both); err != nil {
		t.Fatal(err)
	}
	if later {
		if err := local.Change("e", "place", "", 0, 0, 55); err != nil {
			t.Fatal(err)
		}
		if err := local.Playback("a", local.shelf.find("a").Timeline, 39.5, ""); err != nil {
			t.Fatal(err)
		}
	}
	local.Close()
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDiscardHeldStatusRestoresObservations(t *testing.T) {
	for _, tc := range []struct {
		change, action string
		both, later    bool
	}{
		{"base", "finish", false, false},
		{"audience", "unfinished", true, false},
		{"downgrade", "finish", true, false},
		{"otherBase", "finish", true, true},
	} {
		t.Run(tc.change, func(t *testing.T) {
			var catalog string
			c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
				if path != "catalog" {
					t.Fatal("discard submitted an observation", path)
				}
				return ok(catalog)
			})
			dir := stagedStatus(t, c, tc.action, tc.both, tc.later)
			e, a := c.shelf.find("e"), c.shelf.find("a")
			switch tc.change {
			case "base":
				e.Place.Revision++
			case "otherBase":
				a.Place.Revision++
			case "audience":
				e.AudienceRevision++
			case "downgrade":
				a.ProgressActionsV1 = false
			}
			catalog = progressCatalog(*e, *a)
			review := reviewFor(c, "e")
			raw := c.Downloads("")
			if !strings.Contains(raw, `"Held":true`) || !tc.later && !strings.Contains(raw, "paragraph 50") ||
				tc.change == "downgrade" && !strings.Contains(raw, "0:00:31") ||
				tc.change == "audience" && strings.Contains(raw, "0:00:31") {
				t.Fatal("missing or unsafe position comparison", raw)
			}
			if err := c.ResolveDownload("e", "server", review); err != nil {
				t.Fatal(err)
			}
			if err := c.EnableDownloads(dir); err != nil {
				t.Fatal(err)
			}
			pending := c.cache.Load().Pending
			first := pending["e"]
			if first.Progress != nil || first.Request != "" || first.Later || first.Generation != "genE" ||
				first.Base != 8 || first.OtherBase != 6 || first.AudienceRevision != 0 || first.Device.Manual ||
				first.Device.Finished != (tc.action == "unfinished") || reviewFor(c, "e") == review ||
				c.ResolveDownload("e", "device", review) == nil {
				t.Fatal("missing or rebased original observation", first)
			}
			if tc.later {
				if first.Device.Paragraph != 55 || pending["a"].Device.Seconds != 39.5 {
					t.Fatal("discard overwrote later movement", pending)
				}
			} else if first.Device.Paragraph != 49 || !strings.Contains(string(first.Device.Anchor), `"word":900`) {
				t.Fatal("lost original anchor", first)
			}
			other, exists := pending["a"]
			if exists != tc.both || exists && (other.Generation != "genA" || other.PairRevision != 2 ||
				other.Base != 6 || other.OtherBase != 8 || other.OtherAudienceRevision != 0 ||
				other.Progress != nil || other.Request != "" || other.Device.Manual ||
				!tc.later && other.Device.Seconds != 31.75) {
				t.Fatal("lost companion observation or original binding", other)
			}
			if tc.change == "audience" && strings.Count(c.Downloads(""), `"AudienceChanged":true`) != 2 {
				t.Fatal("a fresh audience review is required", c.Downloads(""))
			}
		})
	}
}

func TestHeldStatusRetainsOnlySameAudiencePlaceRetry(t *testing.T) {
	for _, change := range []string{"downgrade", "audience", "companion"} {
		t.Run(change, func(t *testing.T) {
			var first, catalog string
			var e, a edition
			c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
				if path == "catalog" {
					return ok(catalog)
				}
				var f fields
				if path != "change" || json.Unmarshal([]byte(body), &f) != nil || f["kind"] != "place" {
					t.Fatal("unexpected operation", path, body)
				}
				if change == "companion" && f["item"] == "e" {
					e.Place = place{Revision: 9, Spine: new(0), Paragraph: 49, Anchor: json.RawMessage(encode(f["anchor"]))}
					return ok(encode(receipt{Revision: 9, Place: &e.Place}))
				}
				if first == "" {
					first = body
					if change == "audience" {
						e.AudienceRevision++
					} else {
						e.ProgressActionsV1 = false
					}
					catalog = progressCatalog(e, a)
					return nil, offline
				}
				if (body == first) == (change == "audience") {
					t.Fatal("wrong retry identity for changed scope", first, body)
				}
				if f["item"] == "a" {
					a.Place = place{Revision: 7, Seconds: 31.75}
					return ok(encode(receipt{Revision: 7, Place: &a.Place}))
				}
				return ok(`{"revision":9,"place":{"revision":9,"spine":0,"paragraph":49}}`)
			})
			dir := stagedStatus(t, c, "finish", change == "companion", false)
			e, a = *c.shelf.find("e"), *c.shelf.find("a")
			if err := c.ResolveDownload("e", "device", reviewFor(c, "e")); err == nil || first == "" {
				t.Fatal("expected an interrupted observation", err)
			}
			if err := c.ResolveDownload("e", "server", reviewFor(c, "e")); err != nil {
				t.Fatal(err)
			}
			if err := c.EnableDownloads(dir); err != nil {
				t.Fatal(err)
			}
			id, choice := "e", "retry"
			if change == "companion" {
				id = "a"
			}
			if change == "audience" {
				choice = "device"
			}
			if UnsyncedCount(dir) != 1 || (c.cache.Load().Pending[id].Request == first) != (choice == "retry") {
				t.Fatal("incorrect pending retry", c.Downloads(""))
			}
			if err := c.ResolveDownload(id, choice, reviewFor(c, id)); err != nil || UnsyncedCount(dir) != 0 {
				t.Fatal("place retry failed", err)
			}
		})
	}
}

func TestHeldStatusDiscardIsAtomicAndRedactsReplacement(t *testing.T) {
	var catalog string
	c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
		if path != "catalog" {
			t.Fatal("sent to replacement", path)
		}
		return ok(catalog)
	})
	dir := stagedStatus(t, c, "finish", true, false)
	a := c.shelf.find("a")
	a.Generation, a.Title = "replacement", "Replacement recording"
	catalog = progressCatalog(*c.shelf.find("e"), *a)
	review := reviewFor(c, "e")
	if strings.Contains(c.Downloads(""), "0:00:31") {
		t.Fatal("attached a playhead to a replacement")
	}
	block := filepath.Join(storeRoot(dir), "index.new")
	if err := os.Mkdir(block, 0700); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveDownload("e", "server", review); err != storageError || reviewFor(c, "e") != review || len(c.cache.Load().Pending) != 1 {
		t.Fatal("partial discard", err)
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveDownload("e", "server", review); err != nil {
		t.Fatal(err)
	}
	raw := c.Downloads("")
	if !strings.Contains(raw, `"Unavailable":true`) || strings.Contains(raw, "Replacement recording") || strings.Contains(raw, `"ID":"a"`) ||
		reviewFor(c, "a") != "" || c.ResolveDownload("e", "device", reviewFor(c, "e")) != conflict {
		t.Fatal("exposed or reassigned a superseded edition", raw)
	}
}
