package mobile

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

func accessShelf(t *testing.T, fetch fixture) (*Client, *Sessions) {
	t.Helper()
	c, sessions := negotiated(t, fetch)
	c.shelf.Manage, c.shelf.Analyze = false, false
	c.shelf.snapshot = "base"
	c.shelf.find("e").Tracks = []track{{Bytes: 8, SHA256: strings.Repeat("e", 64)}}
	return c, sessions
}

func accessPage(items []edition, cursor string) (*Reply, error) {
	return ok("{" + privateAccount + `,"snapshot":"next","cursor":"` + cursor + `","items":` + encode(items) + "}")
}

func TestAccessPollStagesResetsWithoutMovingPlayer(t *testing.T) {
	for _, reason := range []string{"profile", "preferences", "more than 50 additions", "unrelated pair", "offline comparison", "expired comparison"} {
		t.Run(reason, func(t *testing.T) {
			var next []edition
			calls := 0
			c, sessions := accessShelf(t, func(path, _, _, _, _ string) (*Reply, error) {
				calls++
				switch path {
				case "catalog?since=base":
					if reason == "more than 50 additions" {
						return accessPage(next[2:52], "delta")
					}
					if reason == "unrelated pair" {
						return accessPage(next[2:], "")
					}
					return &Reply{Code: 410}, nil
				case "catalog":
					if reason == "preferences" {
						return ok("{" + privateAccount + `,"markRead":true,"finishRevision":2,"snapshot":"next","items":` + encode(next) + "}")
					}
					return accessPage(next[:1], "full")
				case "catalog?cursor=full":
					switch reason {
					case "offline comparison":
						return nil, offline
					case "expired comparison":
						return &Reply{Code: 410}, nil
					}
					return accessPage(next[1:], "")
				case "catalog?since=next":
					return accessPage(nil, "")
				}
				t.Fatal(path)
				return nil, invalid
			})
			audio := c.shelf.find("a")
			audio.Timeline, audio.Place.Seconds = 23, 7
			stagePairedPlace(t, c, sessions.dir, false)
			next = slices.Clone(c.shelf.Items)
			next[0].Place.Seconds = 55
			next[0].Contributors = []person{{"x", "New name"}}
			if reason == "more than 50 additions" {
				for i := range 51 {
					b := next[1]
					b.ID, b.Generation, b.Pair = fmt.Sprint("addition-", i), fmt.Sprint("gen-", i), ""
					next = append(next, b)
				}
			}
			if reason == "unrelated pair" {
				for i, id := range []string{"a2", "e2"} {
					b := next[i]
					b.ID, b.Pair = id, ""
					c.shelf.byID[id] = len(c.shelf.Items)
					c.shelf.Items = append(c.shelf.Items, b)
					b.Pair = []string{"e2", "a2"}[i]
					b.PairRevision++
					next = append(next, b)
				}
			}
			before := c.View()
			c.CheckLibraryAccessFor("", "a")
			if c.AccessChanged() || c.NeedsReload() || c.View() != before || !CanOpenSaved(sessions.dir) ||
				c.shelf.find("a").Timeline != 23 || c.shelf.find("a").Place.Seconds != 7 {
				t.Fatal("interrupted authorized playback")
			}
			if data, err := c.Audio("a", "genA", 0, 0, 1); err != nil || len(data) != 1 {
				t.Fatal("offline bytes inaccessible", err)
			}
			if reason == "offline comparison" || reason == "expired comparison" {
				if c.shelf.checked != "" || calls != 3 {
					t.Fatal("advanced past an incomplete comparison")
				}
			} else {
				if c.shelf.checked != "next" {
					t.Fatal("did not advance comparison cursor")
				}
				c.CheckLibraryAccessFor("", "a")
				if c.AccessChanged() {
					t.Fatal("unrelated change stopped playback on next poll")
				}
				if reason == "unrelated pair" {
					c.CheckLibraryAccessFor("e2", "")
					if !c.AccessChanged() {
						t.Fatal("lost track of a changed reader pairing")
					}
				}
			}
		})
	}
}

func TestAccessPollDetectsActualLoss(t *testing.T) {
	for _, reason := range []string{"grant", "permission", "removed", "replacement", "active pair", "active companion", "denied walk"} {
		t.Run(reason, func(t *testing.T) {
			var next []edition
			c, sessions := accessShelf(t, func(path, _, _, _, _ string) (*Reply, error) {
				switch path {
				case "catalog?since=base":
					switch reason {
					case "permission":
						return ok("{" + strings.Replace(privateAccount, `"download":true`, `"download":false`, 1) + `,"snapshot":"new"}`)
					case "removed":
						return ok("{" + privateAccount + `,"snapshot":"new","removed":["a"]}`)
					case "active pair", "active companion":
						return accessPage(next, "")
					}
					return &Reply{Code: 410}, nil
				case "catalog":
					if reason == "denied walk" {
						return &Reply{Code: 403}, nil
					}
					return accessPage(next, "")
				}
				t.Fatal(path)
				return nil, invalid
			})
			stagePairedPlace(t, c, sessions.dir, false)
			next = slices.Clone(c.shelf.Items)
			switch reason {
			case "grant":
				next = next[1:]
				next[0].Pair = ""
			case "replacement":
				next[0].Generation = "replacement"
			case "active pair":
				next[0].PairRevision++
			case "active companion":
				next[1].AudienceRevision++
			}
			c.CheckLibraryAccessFor("", "a")
			if !c.AccessChanged() || CanOpenSaved(sessions.dir) {
				t.Fatal("lost access did not fence saved bytes")
			}
		})
	}
}

func TestLateJobCannotUnlockRevokedDownloads(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var rows []edition
	allow := false
	c, sessions := accessShelf(t, func(path, _, _, _, _ string) (*Reply, error) {
		switch path {
		case "items/a":
			close(started)
			<-release
			b := rows[0]
			b.MapID = "late"
			return ok(encode(b))
		case "catalog?since=base":
			return &Reply{Code: 403}, nil
		case "catalog":
			if allow {
				return accessPage(rows, "")
			}
			return nil, offline
		}
		return nil, invalid
	})
	rows = slices.Clone(c.shelf.Items)
	stagePairedPlace(t, c, sessions.dir, false)
	done := make(chan error, 1)
	go func() { done <- c.Poll("a") }()
	<-started
	c.CheckLibraryAccessFor("", "a")
	close(release)
	if err := <-done; err == nil || c.Reload() == nil || !c.AccessChanged() || CanOpenSaved(sessions.dir) {
		t.Fatal("stale analysis unlocked downloads", err)
	}
	if _, err := OpenSaved(sessions.dir); err != locked {
		t.Fatal("revoked offline lease", err)
	}
	allow = true
	if err := c.Reload(); err != nil || !CanOpenSaved(sessions.dir) || c.AccessChanged() {
		t.Fatal("complete authorized reload did not unlock downloads", err)
	}
}

func TestScopedCollectionKeepsExcludedCompanion(t *testing.T) {
	var writes []string
	c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
		var f fields
		if path != "change" || json.Unmarshal([]byte(body), &f) != nil || f["kind"] != "collection" {
			t.Fatal(path, body)
		}
		writes = append(writes, f["action"].(string)+"/"+f["member"].(string))
		return ok(fmt.Sprintf(`{"revision":%d}`, len(writes)))
	})
	if err := c.ManageScoped("remove", "c", "", "a", 0, "house", ""); err != nil || !slices.Equal(c.shelf.Collections[0].Items, []string{"e"}) {
		t.Fatal("removed excluded edition", err, writes)
	}
	if err := c.ManageScoped("remove", "c", "", "e", 1, "", "shared"); err != missing {
		t.Fatal("removed an invisible member", err)
	}
	if err := c.ManageScoped("add", "c", "", "a", 1, "", "shared"); err != nil {
		t.Fatal(err)
	}
	if err := c.Manage("remove", "c", "", "e", 2); err != nil ||
		!slices.Equal(writes, []string{"remove/a", "add/a", "remove/e", "remove/a"}) || len(c.shelf.Collections[0].Items) > 0 {
		t.Fatal("All books did not remove both", err, writes)
	}
}

// The car offers the file that Continue would open.
func TestCarUsesBrowseRecordingReference(t *testing.T) {
	c, _ := negotiated(t, nil)
	copy := *c.shelf.find("a")
	copy.ID, copy.Pair, copy.Library, copy.Visibility, copy.Place.Seconds = "copy", "", "mine", "private", 45
	c.shelf.byID[copy.ID] = len(c.shelf.Items)
	c.shelf.Items = append(c.shelf.Items, copy)
	check := func(id string) {
		t.Helper()
		var view library
		if json.Unmarshal([]byte(c.View()), &view) != nil || !slices.Equal(view.RecordingIDs, []string{id}) ||
			c.shelf.find("a").Place.Seconds != 0 || c.shelf.find("copy").Place.Seconds != 45 {
			t.Fatal("wrong car projection", view.RecordingIDs)
		}
	}
	check("copy")
	c.shelf.find("copy").Place.Finished = true
	check("a") // nothing to continue, so the joined one leads as in Library
	c.shelf.find("a").Pair, c.shelf.find("e").Pair = "", ""
	check("copy")
}

func TestUnavailablePlacesStayRedactedUntilDiscard(t *testing.T) {
	for _, change := range []string{"removed", "replaced"} {
		t.Run(change, func(t *testing.T) {
			c, sessions := accessShelf(t, func(path, _, _, _, _ string) (*Reply, error) {
				t.Fatal("local discard sent request", path)
				return nil, invalid
			})
			stagePairedPlace(t, c, sessions.dir, true)
			if change == "removed" {
				delete(c.shelf.byID, "a")
			} else {
				c.shelf.find("a").Generation = "replacement"
			}
			if err := c.refreshDownloads(&c.shelf); err != nil {
				t.Fatal(err)
			}
			var view downloadView
			raw := c.Downloads("")
			if json.Unmarshal([]byte(raw), &view) != nil || len(view.Pending) != 1 || !view.Pending[0].Unavailable ||
				strings.Contains(raw, "Recording") || strings.Contains(raw, "genA") || strings.Contains(raw, `"ID":"a"`) {
				t.Fatal("unavailable place leaked metadata or disappeared", raw)
			}
			v := view.Pending[0]
			if c.ResolveDownload(v.ID, "retry", v.Review) == nil || c.ResolveDownload(v.ID, "device", v.Review) == nil ||
				c.ResolveDownload(v.ID, "server", "wrong") == nil || UnsyncedCount(sessions.dir) != 1 {
				t.Fatal("unsafe discard or replay")
			}
			if err := c.ResolveDownload(v.ID, "server", v.Review); err != nil || UnsyncedCount(sessions.dir) != 0 {
				t.Fatal(err)
			}
		})
	}
}

func TestSignOutAfterLosingDownloadPermission(t *testing.T) {
	c, sessions := accessShelf(t, nil)
	stagePairedPlace(t, c, sessions.dir, false)
	s := c.cache.Load()
	first := s.pendingFile()
	other := heldPath(s.root, hashName("another reader"))
	if err := os.WriteFile(other, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	c.shelf.Download = false
	if err := c.refreshDownloads(&c.shelf); err != nil || !sessions.HasHeldPlaces() {
		t.Fatal("missing sign-out warning", err)
	}
	if sessions.Forget() != nil || sessions.RemoveDownloads() != nil || sessions.HasHeldPlaces() {
		t.Fatal("sign out")
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("held file survived sign-out")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("other reader's places erased")
	}
}

func TestConfirmedLossSurvivesInterruptedWalk(t *testing.T) {
	for _, path := range []string{"delta", "reset", "reload", "cold", "cold library", "cold unchanged"} {
		t.Run(path, func(t *testing.T) {
			accountPage := strings.Replace(privateAccount, `"download":true`, `"download":false`, 1)
			if path == "cold unchanged" {
				accountPage = privateAccount
			}
			if path == "cold library" {
				accountPage = strings.ReplaceAll(privateAccount, `{"id":"house","name":"Household","visibility":"shared"},`, "")
			}
			var dir string
			fetch := fixture(func(route, _, _, _, _ string) (*Reply, error) {
				switch route {
				case "info":
					return ok("{" + account + `,"privateLibrariesV1":true}`)
				case "catalog?since=base":
					if path == "reset" {
						return &Reply{Code: 410}, nil
					}
				case "catalog":
					if path == "delta" {
						t.Fatal("continued after a revoked delta")
					}
				case "catalog?cursor=more":
					if CanOpenSaved(dir) != (path == "cold unchanged") {
						t.Fatal("wrong access while awaiting next page")
					}
					return nil, offline
				default:
					t.Fatal(route)
				}
				return ok("{" + accountPage + `,"snapshot":"next","cursor":"more","items":[]}`)
			})
			c, sessions := accessShelf(t, fetch)
			dir = sessions.dir
			stagePairedPlace(t, c, dir, false)
			if !CanOpenSaved(dir) {
				t.Fatal("fixture")
			}
			switch {
			case strings.HasPrefix(path, "cold"):
				c.Disconnect()
				var err error
				c, err = Restore(sessions, fetch)
				if err != nil || c == nil {
					t.Fatal(err)
				}
				defer c.Disconnect()
				if _, err = c.OpenLibrary(); err != offline {
					t.Fatal(err)
				}
			case path == "reload":
				if err := c.Reload(); err != offline {
					t.Fatal(err)
				}
			default:
				c.CheckLibraryAccessFor("", "a")
			}
			retain := path == "cold unchanged"
			if c.AccessChanged() == retain || CanOpenSaved(dir) != retain || UnsyncedCount(dir) != 1 {
				t.Fatal("incorrect lease or lost place")
			}
		})
	}
}
