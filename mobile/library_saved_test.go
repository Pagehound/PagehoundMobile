package mobile

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Commit a complete catalog the way a network walk does.
func refreshed(t *testing.T, c *Client, next ...*library) {
	t.Helper()
	lib := &c.shelf
	if len(next) == 1 {
		lib = next[0]
	}
	disk.Lock()
	scope := accountScope(c.sessionAccount, lib.PrivateLibrariesV1)
	disk.Unlock()
	p := packCatalog(lib, scope)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.commitCatalog(lib, p, c.accessRound.Load()) {
		t.Fatal("catalog was not committed")
	}
	c.shelf = *lib
}

// The waveforms in an account's folder, without the saved list.
func waveNames(folder string) (names []string) {
	files, _ := os.ReadDir(folder)
	for _, f := range files {
		if f.Name() == "new" || hexDigest.MatchString(f.Name()) {
			names = append(names, f.Name())
		}
	}
	return names
}

// Two editions of one book and a recording of its own, for an account with
// or without downloads.
func listedClient(t *testing.T, dir string, downloads bool, f fixture) (*Client, *Sessions) {
	t.Helper()
	c, sessions := accessShelf(t, f)
	c.shelf.Download = downloads
	b := *c.shelf.find("a")
	b.ID, b.Generation, b.Pair, b.MapID, b.Title, b.Library, b.Visibility = "secret", "genS", "", "", "Withdrawn", "mine", "private"
	b.AudienceRevision = 1
	c.shelf.byID["secret"] = len(c.shelf.Items)
	c.shelf.Items = append(c.shelf.Items, b)
	sessions.dir = dir
	sessions.Remember(c)
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	return c, sessions
}

func viewed(t *testing.T, c *Client) (v library) {
	t.Helper()
	if err := json.Unmarshal([]byte(c.View()), &v); err != nil {
		t.Fatal(err)
	}
	v.byID = map[string]int{}
	for i := range v.Items {
		v.byID[v.Items[i].ID] = i
	}
	return v
}

func openSaved(t *testing.T, dir string) *Client {
	t.Helper()
	local, err := OpenSaved(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(local.Disconnect)
	return local
}

func TestSavedLibraryKeepsWholeRows(t *testing.T) {
	for _, downloads := range []bool{true, false} {
		dir := t.TempDir()
		c, _ := listedClient(t, dir, downloads, nil)
		a := c.shelf.find("a")
		a.Rating, a.Tags, a.Place.Revision, a.Place.Seconds = 4, []string{"Slow"}, 7, 12
		a.Previous, a.Held = &prior{}, nil
		c.shelf.find("secret").Held = []hold{{}}
		c.shelf.Manage, c.shelf.Upload, c.shelf.Admin = true, true, true
		c.shelf.Collections = []collection{{ID: "c", Name: "Winter", Items: []string{"a"}}}
		c.shelf.taken = time.Now().Unix() - 3600
		refreshed(t, c)
		taken := c.shelf.taken
		if downloads {
			keep(t, c, "a")
		}
		c.Disconnect()
		if !CanOpenSaved(dir) {
			t.Fatal("no saved library")
		}
		local := openSaved(t, dir)
		s, row := &local.shelf, local.shelf.find("a")
		if len(s.Items) != 3 || row.Rating != 4 || len(row.Tags) != 1 || row.Place.Seconds != 12 || row.Previous != nil || row.Stored != downloads ||
			!s.find("secret").ListeningHeld || s.find("secret").Held != nil {
			t.Fatal("rows", encode(row))
		}
		if s.Manage || s.Upload || s.Admin || s.UploadOptions != nil || len(s.Libraries) != 2 || len(s.Collections) != 1 {
			t.Fatal("rights that need a server")
		}
		if want := map[bool][]string{true: {"a"}, false: {}}[downloads]; !slices.Equal(viewed(t, local).RecordingIDs, want) {
			t.Fatal("playable recordings", s.RecordingIDs)
		}
		if local.SavedAt() != taken || !local.Offline() || local.AccessEnded() || local.CheckAccess() != nil {
			t.Fatal("lease", local.SavedAt())
		}
		if _, err := local.Section("e", 0); err != connectFirst && (downloads || err != denied) {
			t.Fatal(err)
		}
		if _, err := local.Audio("secret", "genS", 0, 0, 4); err != connectFirst {
			t.Fatal(err)
		}
		if local.shelf.find("a").MapID != "" || local.shelf.find("a").ProgressActionsV1 {
			t.Fatal("half of a pair kept its map or progress actions")
		}
		if err := local.Change("a", "rating", "", 2, 0, 0); err != onlineOnly {
			t.Fatal(err)
		}
	}
}

// A saved copy wins when both libraries have the same recording.
func TestStoredCopyWinsOffline(t *testing.T) {
	for _, stored := range []string{"private", "shared", ""} {
		dir := t.TempDir()
		c, _ := listedClient(t, dir, true, nil)
		c.shelf.find("a").Pair, c.shelf.find("e").Pair = "", ""
		b := c.shelf.find("secret")
		b.Generation = "genA"
		refreshed(t, c)
		ids := map[string]string{"private": "secret", "shared": "a"}
		if stored != "" {
			keep(t, c, ids[stored])
		}
		c.Disconnect()
		local := openSaved(t, dir)
		rows := local.shelf.browse("Books", "", "", "audio", "", "", "")
		if len(rows) != 1 || stored != "" && rows[0].ID != ids[stored] {
			t.Fatal(stored, rows)
		}
		want := []string{ids[stored]}
		if stored == "" {
			want = []string{}
		}
		if got := viewed(t, local).RecordingIDs; !slices.Equal(got, want) {
			t.Fatal("playable", stored, got)
		}
		local.Disconnect()
	}
}

// Stop the commit between every two steps. A book that was withdrawn by the
// new catalog must never come back, listed or downloaded.
func TestInterruptedCommitNeverShowsWithdrawnBook(t *testing.T) {
	for _, downloads := range []bool{true, false} {
		for step := range 6 {
			dir := t.TempDir()
			c, _ := listedClient(t, dir, downloads, nil)
			if downloads {
				keep(t, c, "secret", "a")
			}
			next := c.shelf
			next.Items, next.byID = slices.Clone(c.shelf.Items[:2]), map[string]int{"a": 0, "e": 1}
			next.taken = time.Now().Unix()
			disk.Lock()
			scope := accountScope(c.sessionAccount, true)
			var lease *libraryLease
			if step == 1 {
				lockLease(c.waveDir) // only the lease was written
			}
			if step == 5 { // the lease can't be written, and then the process ends
				if os.Mkdir(leaseFile(c.waveDir)+".new", 0700) != nil {
					t.Fatal("setup")
				}
				if c.beginLibrary(&next, packCatalog(&next, scope)) != nil {
					t.Fatal("lease")
				}
			} else if step >= 2 {
				lease = c.beginLibrary(&next, packCatalog(&next, scope))
			}
			if step == 3 || step == 4 {
				c.reconcileStore(&next, true)
			}
			if step == 4 {
				c.finishLibrary(lease)
			}
			disk.Unlock()
			c.Disconnect()
			local, err := OpenSaved(dir)
			switch step {
			case 0: // nothing was committed, so the old list is still the last sync
				if err != nil || local.shelf.find("secret") == nil {
					t.Fatal("before", err)
				}
			case 4:
				if err != nil || local.shelf.find("secret") != nil || local.shelf.find("a") == nil {
					t.Fatal("after", err)
				}
			default:
				if err == nil || CanOpenSaved(dir) {
					t.Fatal("open in the middle of a commit", step, err)
				}
			}
			if local != nil {
				local.Disconnect()
			}
		}
	}
}

func TestFailedListWriteFallsBackSafely(t *testing.T) {
	for _, fail := range []string{"list", "list and delete", "lease", "index"} {
		t.Run(fail, func(t *testing.T) {
			dir := t.TempDir()
			c, _ := listedClient(t, dir, true, nil)
			keep(t, c, "a", "secret")
			folder := c.waveDir
			block := func(path string) {
				if os.RemoveAll(path) != nil || os.MkdirAll(filepath.Join(path, "x"), 0700) != nil {
					t.Fatal("setup")
				}
			}
			switch fail {
			case "list":
				block(listFile(folder) + ".new")
			case "list and delete":
				block(listFile(folder))
			case "lease":
				block(leaseFile(folder) + ".new")
			case "index":
				block(filepath.Join(storeRoot(dir), "index.new"))
			}
			next := c.shelf
			next.Items, next.byID = slices.Clone(c.shelf.Items[:2]), map[string]int{"a": 0, "e": 1}
			refreshed(t, c, &next)
			c.Disconnect()
			local, err := OpenSaved(dir)
			// Downloads agree with the new catalog, so they may open alone.
			alone := fail == "list" || fail == "lease"
			if (err == nil) != alone {
				t.Fatal(err)
			}
			if alone {
				if len(local.shelf.Items) != 1 || local.shelf.find("a") == nil || local.SavedAt() != 0 {
					t.Fatal("not only the downloads", encode(local.shelf.Items))
				}
				local.Disconnect()
			}
		})
	}
}

func TestDamagedListIsDiscarded(t *testing.T) {
	full := libraryUnpacked
	t.Cleanup(func() { libraryUnpacked = full })
	for name, damage := range map[string]func(string, []byte, *Client) []byte{
		"truncated": func(_ string, data []byte, _ *Client) []byte { return data[:len(data)-6] },
		"empty":     func(string, []byte, *Client) []byte { return nil },
		"scope": func(_ string, _ []byte, c *Client) []byte {
			return packLibrary(&c.shelf, hashName("another scope")).data
		},
		"format": func(string, []byte, *Client) []byte {
			var out bytes.Buffer
			z := gzip.NewWriter(&out)
			z.Write([]byte(`{"Format":99}`))
			z.Close()
			return out.Bytes()
		},
		"oversized": func(_ string, data []byte, _ *Client) []byte {
			libraryUnpacked = 200
			return data
		},
		"trailing garbage": func(_ string, data []byte, _ *Client) []byte { return append(data, "extra"...) },
	} {
		for _, downloads := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				libraryUnpacked = full
				dir := t.TempDir()
				c, _ := listedClient(t, dir, downloads, nil)
				if downloads {
					keep(t, c, "a")
				}
				path := listFile(c.waveDir)
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, damage(path, data, c), 0600); err != nil {
					t.Fatal(err)
				}
				c.Disconnect()
				local, err := OpenSaved(dir)
				if downloads && (err != nil || len(local.shelf.Items) != 1 || local.SavedAt() != 0) || !downloads && err == nil {
					t.Fatal("opened a damaged list", err)
				}
				if local != nil {
					local.Disconnect()
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("kept a damaged list")
				}
			})
		}
	}
}

func TestLeaseOfSavedLibrary(t *testing.T) {
	const day = 24 * 3600
	for _, downloads := range []bool{true, false} {
		for age := range int64(9) {
			dir := t.TempDir()
			c, _ := listedClient(t, dir, downloads, nil)
			if downloads {
				keep(t, c, "a")
			}
			// Every complete refresh renews, from the time of that catalog.
			c.shelf.taken = time.Now().Unix() - age*day
			refreshed(t, c)
			c.Disconnect()
			if CanOpenSaved(dir) != (age < 7) {
				t.Fatal("day", age)
			}
			local, err := OpenSaved(dir)
			if (err == nil) != (age < 7) {
				t.Fatal("day", age, err)
			}
			if local == nil {
				continue
			}
			switch age {
			case 1: // runs out while open
				local.leaseUntil.Store(time.Now().Unix() - 1)
			case 2: // the clock was turned back
				local.leaseSeen.Store(time.Now().Unix() + 3600)
			default:
				local.Disconnect()
				continue
			}
			if !local.AccessEnded() || local.CheckAccess() != locked || local.Waveform("a", "genA") != "" {
				t.Fatal("stayed open", age)
			}
			local.Disconnect()
			if CanOpenSaved(dir) {
				t.Fatal("reopened", age)
			}
		}
	}
	// The minute steps are saved, so turning the clock back can't extend it.
	dir := t.TempDir()
	c, _ := listedClient(t, dir, false, nil)
	c.Disconnect()
	local := openSaved(t, dir)
	local.leaseSeen.Store(time.Now().Unix() - 120)
	if local.CheckAccess() != nil || local.leaseSeen.Load() < time.Now().Unix()-1 {
		t.Fatal("did not note the time")
	}
}

// The first start after the update has downloads and no list.
func TestUpgradeWithoutList(t *testing.T) {
	dir := t.TempDir()
	c, _ := listedClient(t, dir, true, nil)
	keep(t, c, "a")
	folder := c.waveDir
	c.Disconnect()
	if os.RemoveAll(folder) != nil {
		t.Fatal("setup")
	}
	local := openSaved(t, dir)
	if len(local.shelf.Items) != 1 || !local.shelf.find("a").Stored || local.SavedAt() != 0 || local.AccessEnded() || local.CheckAccess() != nil {
		t.Fatal("downloads only")
	}
	local.Disconnect()
	c, _ = listedClient(t, dir, true, nil)
	c.Disconnect()
	local = openSaved(t, dir)
	if len(local.shelf.Items) != 3 || !local.shelf.find("a").Stored {
		t.Fatal("no list after the first sync")
	}
}

func TestOwnChangesReachSavedList(t *testing.T) {
	dir := t.TempDir()
	c, _ := listedClient(t, dir, false, func(path, body, _, _, _ string) (*Reply, error) {
		return ok(`{"revision":3,"otherRevision":3}`)
	})
	path := listFile(c.waveDir)
	first, _ := os.ReadFile(path)
	c.SaveLibrary()
	if same, _ := os.ReadFile(path); !bytes.Equal(first, same) {
		t.Fatal("saved without a change")
	}
	if err := c.Change("a", "rating", "", 5, 0, 0); err != nil {
		t.Fatal(err)
	}
	c.saveSoon()
	if same, _ := os.ReadFile(path); !bytes.Equal(first, same) || c.listDirty.Load() == 0 {
		t.Fatal("saved at once")
	}
	c.listDirty.Store(time.Now().Unix() - 61)
	c.saveSoon()
	if same, _ := os.ReadFile(path); bytes.Equal(first, same) || c.listDirty.Load() != 0 {
		t.Fatal("not saved after a minute")
	}
	c.Disconnect()
	if local := openSaved(t, dir); local.shelf.find("a").Rating != 5 || local.shelf.find("e").Rating != 5 {
		t.Fatal("rating lost")
	}
}

func TestLateSaveOfListIsRefused(t *testing.T) {
	for _, change := range []string{"revoked", "rejected", "signed out", "switched", "stale", "closed", "newer catalog"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			c, sessions := listedClient(t, dir, true, func(string, string, string, string, string) (*Reply, error) { return &Reply{Code: 401}, nil })
			folder := c.waveDir
			c.mu.Lock()
			c.shelf.find("a").Rating = 5
			c.touched()
			c.mu.Unlock()
			switch change {
			case "revoked":
				c.revokeAccess()
			case "rejected":
				c.endSession()
			case "signed out":
				if sessions.Forget() != nil || sessions.RemoveDownloads() != nil {
					t.Fatal("sign out")
				}
			case "switched":
				d := waveClient(t, "", serveWave)
				d.login.UserID = "second"
				if err := d.EnableDownloads(dir); err != nil {
					t.Fatal(err)
				}
			case "stale":
				c.stale.Store(true)
			case "closed":
				c.Disconnect()
			case "newer catalog":
				next := c.shelf
				next.Items = slices.Clone(next.Items)
				next.Items[0].Rating = 3
				refreshed(t, c, &next)
			}
			before, _ := os.ReadFile(listFile(folder))
			c.SaveLibrary()
			after, _ := os.ReadFile(listFile(folder))
			if !bytes.Equal(before, after) {
				t.Fatal("wrote a late list")
			}
			if gone := change != "stale" && change != "closed" && change != "newer catalog"; gone && len(after) != 0 {
				t.Fatal("kept the list")
			}
		})
	}
}

// Both apps confirm a sign-out in this order.
func TestSignOutAndSwitchLeaveNoList(t *testing.T) {
	for _, downloads := range []bool{true, false} {
		dir := t.TempDir()
		c, sessions := listedClient(t, dir, downloads, nil)
		if sessions.Forget() != nil || sessions.RemoveDownloads() != nil {
			t.Fatal("sign out")
		}
		c.Close()
		if files, _ := os.ReadDir(dir); len(files) != 0 || CanOpenSaved(dir) {
			t.Fatal("left behind", files)
		}
		// Offline, before any client owns the files.
		c, sessions = listedClient(t, dir, downloads, nil)
		c.Disconnect()
		local := openSaved(t, dir)
		if sessions.Forget() != nil || sessions.RemoveDownloads() != nil {
			t.Fatal("sign out offline")
		}
		local.Close()
		if files, _ := os.ReadDir(dir); len(files) != 0 {
			t.Fatal("left behind offline", files)
		}
		c, _ = listedClient(t, dir, downloads, nil)
		old := c.waveDir
		d := waveClient(t, "", serveWave)
		d.login.UserID, d.shelf.Download = "second", downloads
		if err := d.EnableDownloads(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Fatal("kept the list of the other account")
		}
		d.Disconnect()
		if openSaved(t, dir).shelf.find("secret") != nil {
			t.Fatal("showed the other account's book")
		}
	}
}

// One saved account, restarted against a server that answers with f.
func restarted(t *testing.T, downloads bool, f fixture, edit ...func(*library)) (dir string, c *Client, local *Client) {
	t.Helper()
	dir = t.TempDir()
	first, sessions := listedClient(t, dir, downloads, nil)
	for _, change := range edit {
		change(&first.shelf)
		refreshed(t, first)
	}
	if downloads {
		keep(t, first, "a")
		refreshed(t, first)
	}
	first.Disconnect()
	local = openSaved(t, dir)
	c, err := Restore(sessions, fixture(func(path, body, token, span, tag string) (*Reply, error) {
		if path == "info" {
			return ok("{" + account + `,"privateLibrariesV1":true}`)
		}
		return f(path, body, token, span, tag)
	}))
	if err != nil || c == nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Disconnect)
	return dir, c, local
}

func savedPage(download bool, snapshot, cursor string, items []edition) (*Reply, error) {
	text := privateAccount
	if !download {
		text = strings.Replace(text, `"download":true`, `"download":false`, 1)
	}
	return ok("{" + text + `,"snapshot":"` + snapshot + `","cursor":"` + cursor + `","items":` + encode(items) + "}")
}

func TestReconnectKeepsSavedLibraryUntilAccessIsLost(t *testing.T) {
	pause := walkDelay
	walkDelay = time.Millisecond
	t.Cleanup(func() { walkDelay = pause })
	withoutPrivate := strings.ReplaceAll(privateAccount, `,{"id":"mine","name":"Private","visibility":"private"}`, "")
	for name, test := range map[string]struct {
		answer fixture
		lost   bool
	}{
		"no answer": {func(string, string, string, string, string) (*Reply, error) { return nil, offline }, false},
		"changing":  {func(string, string, string, string, string) (*Reply, error) { return &Reply{Code: 410}, nil }, false},
		"proxy":     {func(string, string, string, string, string) (*Reply, error) { return &Reply{Code: 502}, nil }, false},
		"forbidden": {func(string, string, string, string, string) (*Reply, error) { return &Reply{Code: 403}, nil }, true},
		"interrupted": {func(path, _, _, _, _ string) (*Reply, error) {
			if path == "catalog" {
				return savedPage(true, "next", "more", nil)
			}
			return nil, offline
		}, false},
		"library gone, interrupted": {func(path, _, _, _, _ string) (*Reply, error) {
			if path == "catalog" {
				return ok("{" + withoutPrivate + `,"snapshot":"next","cursor":"more","items":[]}`)
			}
			return nil, offline
		}, true},
		"rejected": {func(string, string, string, string, string) (*Reply, error) { return &Reply{Code: 401}, nil }, true},
	} {
		for _, downloads := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				answer := test.answer
				if !downloads {
					// A streaming account that was streaming lost nothing.
					answer = func(path, body, token, span, tag string) (*Reply, error) {
						r, err := test.answer(path, body, token, span, tag)
						if r != nil {
							copy := *r
							copy.Data = bytes.Replace(r.Data, []byte(`"download":true`), []byte(`"download":false`), 1)
							r = &copy
						}
						return r, err
					}
				}
				dir, c, local := restarted(t, downloads, answer)
				if _, err := c.OpenLibrary(); err == nil && name != "changing" {
					t.Fatal("opened")
				}
				if local.AccessEnded() != test.lost || local.SessionEnded() != (name == "rejected") {
					t.Fatal("offline library", local.AccessEnded(), local.SessionEnded())
				}
				if CanOpenSaved(dir) == test.lost {
					t.Fatal("next start")
				}
				if _, err := os.Stat(listFile(waveFolder(storeRoot(dir), savedAccount(storeRoot(dir))))); (err != nil) != test.lost {
					t.Fatal("list", err)
				}
				if !test.lost && (local.CheckAccess() != nil || local.shelf.find("secret") == nil) {
					t.Fatal("disturbed the offline library")
				}
			})
		}
	}
}

// The app may throw a finished attempt away, for example because playback
// started. The loss it found counts anyway, even on the only page.
func TestLossOnOnlyPageCounts(t *testing.T) {
	for _, downloads := range []bool{true, false} {
		walks := 0
		var rows []edition
		dir, c, local := restarted(t, downloads, func(path, _, _, _, _ string) (*Reply, error) {
			walks++
			text := strings.ReplaceAll(privateAccount, `,{"id":"mine","name":"Private","visibility":"private"}`, "")
			if !downloads {
				text = strings.Replace(text, `"download":true`, `"download":false`, 1)
			}
			return ok("{" + text + `,"snapshot":"next","cursor":"","items":` + encode(rows) + "}")
		}, func(lib *library) {
			lib.find("a").Pair, lib.find("a").MapID = "", ""
			lib.find("e").Pair, lib.find("e").MapID = "", ""
		})
		// The other library and its recording stay as they were.
		rows = slices.Clone(local.shelf.Items[:1])
		rows[0].Stored, rows[0].Timeline = false, 0
		if downloads {
			if err := local.Playback("a", local.shelf.find("a").Timeline, 25, ""); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := c.OpenLibrary(); err != nil || walks != 1 || c.AccessChanged() {
			t.Fatal("the same answer is not outdated", err, walks)
		}
		if !local.AccessEnded() || CanOpenSaved(dir) {
			t.Fatal("kept a withdrawn library")
		}
		if err := c.EnableDownloads(dir); err != nil {
			t.Fatal(err)
		}
		if downloads {
			var view library
			if json.Unmarshal([]byte(c.View()), &view) != nil || view.Items[0].Place.Seconds != 25 || c.shelf.find("a").Place.Seconds == 25 {
				t.Fatal("did not continue in the library that remains")
			}
			if err := c.Playback("a", c.shelf.find("a").Timeline, 27, ""); err != nil || UnsyncedCount(dir) != 1 {
				t.Fatal("go on", err)
			}
		}
		local.Disconnect()
		c.Disconnect()
		if next := openSaved(t, dir); len(next.shelf.Items) != 1 || next.shelf.find("secret") != nil {
			t.Fatal("new library")
		}
	}
}

// An offline library whose files went to a login that then failed must close.
func TestFailedAttachClosesOfflineLibrary(t *testing.T) {
	for _, downloads := range []bool{true, false} {
		var rows []edition
		dir, c, local := restarted(t, downloads, func(string, string, string, string, string) (*Reply, error) {
			return savedPage(downloads, "next", "", rows)
		})
		rows = slices.Clone(local.shelf.Items[:2])
		if _, err := c.OpenLibrary(); err != nil || local.AccessEnded() {
			t.Fatal(err)
		}
		stuck := waveFolder(storeRoot(dir), hashName("another account"))
		if os.Mkdir(stuck, 0700) != nil || os.WriteFile(filepath.Join(stuck, "x"), nil, 0600) != nil || os.Chmod(stuck, 0500) != nil {
			t.Fatal("setup")
		}
		defer os.Chmod(stuck, 0700)
		if err := c.EnableDownloads(dir); err != storageError {
			t.Fatal(err)
		}
		if !local.AccessEnded() || CanOpenSaved(dir) {
			t.Fatal("kept an outdated library open")
		}
	}
}

func TestUnpreparedStorageKeepsNoList(t *testing.T) {
	for _, downloads := range []bool{true, false} {
		dir := t.TempDir()
		c, _ := listedClient(t, dir, downloads, nil)
		folder := c.waveDir
		c.Disconnect()
		c, _ = accessShelf(t, nil)
		c.shelf.Download = downloads
		_ = c.StorageUnavailable(dir)
		if _, err := os.Stat(listFile(folder)); !os.IsNotExist(err) || CanOpenSaved(dir) {
			t.Fatal("kept a list that can't be protected")
		}
	}
}

// A bearer that only needs renewing, or a proxy in the way, is no loss.
func TestRenewalKeepsSavedLibrary(t *testing.T) {
	for _, proxy := range []bool{true, false} {
		var rows []edition
		dir, c, local := restarted(t, false, func(path, _, token, _, _ string) (*Reply, error) {
			if path == "refresh" {
				if proxy {
					return &Reply{Code: 403}, nil
				}
				return ok("{" + privateAccount + `,"accessToken":"second","refreshToken":"next"}`)
			}
			if token != "second" {
				return &Reply{Code: 401}, nil
			}
			return savedPage(false, "next", "", rows)
		})
		rows = slices.Clone(local.shelf.Items)
		if _, err := c.OpenLibrary(); (err != nil) != proxy {
			t.Fatal(err)
		}
		if local.AccessEnded() || local.SessionEnded() || !CanOpenSaved(dir) {
			t.Fatal("took it for a loss", proxy)
		}
	}
}

func TestDownloadRightLost(t *testing.T) {
	dir, c, local := restarted(t, true, func(path, _, _, _, _ string) (*Reply, error) {
		if path == "catalog" {
			return savedPage(false, "next", "more", nil)
		}
		return nil, offline
	})
	if _, err := c.OpenLibrary(); err == nil || !local.AccessEnded() || CanOpenSaved(dir) {
		t.Fatal("kept the library", err)
	}
}

// A withdrawn private book goes at the next sync, also after a restart.
func TestWithdrawnBookGoesAtNextSync(t *testing.T) {
	for _, downloads := range []bool{true, false} {
		var rows []edition
		dir, c, local := restarted(t, downloads, func(path, _, _, _, _ string) (*Reply, error) {
			return savedPage(downloads, "next", "", rows)
		})
		rows = slices.Clone(local.shelf.Items[:2])
		for i := range rows {
			rows[i].Waveform = ""
		}
		if _, err := c.OpenLibrary(); err != nil {
			t.Fatal(err)
		}
		// Loading alone changes nothing on the device.
		if local.AccessEnded() || local.shelf.find("secret") == nil || !CanOpenSaved(dir) {
			t.Fatal("changed before the switch")
		}
		if err := c.EnableDownloads(dir); err != nil {
			t.Fatal(err)
		}
		local.Disconnect()
		c.Disconnect()
		next := openSaved(t, dir)
		if next.shelf.find("secret") != nil || len(next.shelf.Items) != 2 {
			t.Fatal("came back")
		}
	}
}

func TestOldWalkCannotUndoRevocation(t *testing.T) {
	started, finish := make(chan bool), make(chan bool)
	walks := 0
	var rows []edition
	dir := t.TempDir()
	c, _ := listedClient(t, dir, true, func(path, _, _, _, _ string) (*Reply, error) {
		if walks++; walks == 1 {
			started <- true
			<-finish
			return savedPage(true, "old", "", rows)
		}
		return nil, offline
	})
	rows = slices.Clone(c.shelf.Items)
	result := make(chan error)
	go func() { result <- c.Reload() }()
	<-started
	c.revokeAccess()
	close(finish)
	if err := <-result; err != offline || walks != 2 || !c.AccessChanged() || CanOpenSaved(dir) {
		t.Fatal("an older answer restored access", err, walks)
	}
}

func TestScopeUpgradeFencesSavedList(t *testing.T) {
	for _, kind := range []string{"downloads", "streaming", "before this version"} {
		downloads := kind != "streaming"
		dir := t.TempDir()
		old := waveClient(t, "", serveWave)
		old.shelf.Download = downloads
		sessions := NewSessions(&testVault{}, dir)
		sessions.Remember(old)
		if err := old.EnableDownloads(dir); err != nil {
			t.Fatal(err)
		}
		folder := old.waveDir
		if kind == "before this version" {
			keep(t, old, "a")
			if os.RemoveAll(folder) != nil {
				t.Fatal("setup")
			}
		}
		old.Disconnect()
		local := openSaved(t, dir)
		c, err := Restore(sessions, fixture(func(path, _, _, _, _ string) (*Reply, error) {
			switch path {
			case "info", "session/capabilities":
				return ok("{" + account + `,"privateLibrariesV1":true}`)
			}
			return nil, offline
		}))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Disconnect()
		if _, err := c.OpenLibrary(); err != offline || !local.AccessEnded() || local.SessionEnded() {
			t.Fatal("kept the old scope open", err)
		}
		if _, err := os.Stat(listFile(folder)); !os.IsNotExist(err) || CanOpenSaved(dir) {
			t.Fatal("kept the old scope")
		}
	}
}

// Only the login that the session names may remove what is saved.
func TestLateRejectionAfterNewSignIn(t *testing.T) {
	dir := t.TempDir()
	c, sessions := listedClient(t, dir, true, func(string, string, string, string, string) (*Reply, error) { return &Reply{Code: 401}, nil })
	next, _ := accessShelf(t, nil)
	sessions.Remember(next)
	if err := next.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	c.endSession()
	c.revokeAccess()
	if !CanOpenSaved(dir) || next.AccessEnded() {
		t.Fatal("an older login locked the new one")
	}
	if err := c.EnableDownloads(dir); err != denied {
		t.Fatal("an older login took the files", err)
	}
}

// Listen offline, reconnect, and go on from the place on this device.
func TestPlacesContinueAfterReconnect(t *testing.T) {
	for _, change := range []string{"none", "server moved", "pair changed", "plain start"} {
		t.Run(change, func(t *testing.T) {
			var rows []edition
			dir, c, local := restarted(t, true, func(path, _, _, _, _ string) (*Reply, error) {
				return savedPage(true, "next", "", rows)
			})
			rows = slices.Clone(local.shelf.Items)
			for i := range rows {
				rows[i].Timeline, rows[i].Stored = 0, false
			}
			if err := local.Playback("a", local.shelf.find("a").Timeline, 25, ""); err != nil {
				t.Fatal(err)
			}
			switch change {
			case "server moved":
				rows[0].Place.Revision, rows[0].Place.Seconds = 9, 60
			case "pair changed":
				rows[0].PairRevision += 3
				rows[1].PairRevision += 3
			case "plain start":
				local.Disconnect()
				disk.Lock()
				delete(disk.owners, storeRoot(dir))
				disk.Unlock()
			}
			if _, err := c.OpenLibrary(); err != nil {
				t.Fatal(err)
			}
			if err := c.EnableDownloads(dir); err != nil {
				t.Fatal(err)
			}
			local.Disconnect()
			var view library
			if json.Unmarshal([]byte(c.View()), &view) != nil {
				t.Fatal("view")
			}
			continues := change == "none" || change == "server moved"
			if got := view.Items[0].Place.Seconds; (got == 25) != continues {
				t.Fatal("place", got)
			}
			if c.shelf.find("a").Place.Seconds == 25 || UnsyncedCount(dir) != 1 {
				t.Fatal("the confirmed place or the review is gone")
			}
			// Continue lists it from the same place, in both views.
			// The page of a book with another file says the same as its tile.
			c.shelf.find("a").Pair, c.shelf.find("e").Pair = "", ""
			c.shelf.find("secret").Generation = "genA"
			if rows := editionsOf(t, c, "a"); len(rows) != 2 || strings.Contains(rows[0].Detail, "0:45 left") != continues {
				t.Fatal("editions", rows)
			}
			c.shelf.find("a").Pair, c.shelf.find("e").Pair = "e", "a"
			c.shelf.find("secret").Generation = "genS"
			if inProgress := len(c.BrowseScoped("Books", "", "", "audio", "current", "", "house", "shared")) > 2; inProgress != continues {
				t.Fatal("not under the progress filter")
			}
			if continues {
				if err := c.Playback("a", c.shelf.find("a").Timeline, 27, ""); err != nil || UnsyncedCount(dir) != 1 {
					t.Fatal("go on", err)
				}
			}
		})
	}
}

// A book started offline from zero appears in Continue, latest first, until
// its review is settled. Its companion asks for that review too.
func TestStartedOfflineIsListedInContinue(t *testing.T) {
	var rows []edition
	dir, c, local := restarted(t, true, func(path, _, _, _, _ string) (*Reply, error) {
		return savedPage(true, "next", "", rows)
	})
	rows = slices.Clone(local.shelf.Items)
	for i := range rows {
		rows[i].Timeline, rows[i].Stored, rows[i].ProgressActionsV1 = 0, false, true
	}
	rows[2].Place = place{Revision: 2, Seconds: 9, Updated: 1000}
	if err := local.Playback("a", local.shelf.find("a").Timeline, 25, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.OpenLibrary(); err != nil {
		t.Fatal(err)
	}
	if err := c.EnableDownloads(dir); err != nil || !c.ContinuesOffline() {
		t.Fatal(err)
	}
	local.Disconnect()
	list := func() (ids []string) {
		var tiles []tile
		if json.Unmarshal([]byte(c.Browse("Books", "", "", "", "continue", "recent", "")), &tiles) != nil {
			t.Fatal("browse")
		}
		for _, t := range tiles {
			ids = append(ids, t.RecentID)
		}
		return ids
	}
	if got := list(); !slices.Equal(got, []string{"a", "secret"}) {
		t.Fatal(got)
	}
	e, a := c.shelf.find("e"), c.shelf.find("a")
	if err := c.Progress("e", "finish", false, e.Generation, e.PairRevision, e.Place.Revision, a.Place.Revision, a.Generation); err != reviewPlaces {
		t.Fatal(err)
	}
	var view downloadView
	if json.Unmarshal([]byte(c.Downloads("")), &view) != nil || len(view.Pending) != 1 {
		t.Fatal("review")
	}
	if err := c.ResolveDownload("a", "server", view.Pending[0].Review); err != nil {
		t.Fatal(err)
	}
	if got := list(); !slices.Equal(got, []string{"secret"}) || c.ContinuesOffline() || UnsyncedCount(dir) != 0 {
		t.Fatal("after the review", got)
	}
}

// Books with everything a real catalog has, half of them in pairs.
func largeLibrary(works int) library {
	lib := library{Download: true, PrivateLibrariesV1: true, byID: map[string]int{},
		Libraries: []destination{{ID: "house", Name: "Household", Visibility: "shared"}}, taken: time.Now().Unix()}
	words := strings.Fields("salt coast lantern winter harbor glass signal orchard thunder quiet marsh compass ember tide hollow")
	random := rand.New(rand.NewPCG(1, 2))
	text := func(n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = words[random.IntN(len(words))]
		}
		return strings.Join(out, " ")
	}
	add := func(b edition) {
		lib.byID[b.ID] = len(lib.Items)
		lib.Items = append(lib.Items, b)
	}
	for i := range works {
		b := edition{ID: fmt.Sprintf("book%05d", i), Generation: hashName(fmt.Sprint(i)), Kind: "audio", Library: "house", Visibility: "shared",
			AudienceRevision: 1, Title: text(4), Author: text(2), Description: text(90), Tags: []string{text(1), text(1)}, Narrators: []string{text(2)},
			Genres: []string{text(1)}, Contributors: []person{{ID: fmt.Sprintf("p%d", i%300), Name: text(2)}},
			SeriesList: []series{{ID: fmt.Sprintf("s%d", i%200), Name: text(3), Number: fmt.Sprint(i % 9)}}, Place: place{Revision: 3, Seconds: float64(i % 5000), Updated: int64(i)}}
		for j := range 8 {
			b.Tracks = append(b.Tracks, track{Bytes: 50 << 20, Seconds: 3600, Offset: float64(j) * 3600, SHA256: hashName(fmt.Sprint(i, j))})
		}
		for j := range 24 {
			b.Chapters = append(b.Chapters, chapter{Title: text(3), Start: float64(j) * 1200})
		}
		if i%2 == 0 {
			e := b
			e.ID, e.Kind, e.Pair, e.Generation, e.Chapters, e.Tracks = "e"+b.ID, "epub", b.ID, hashName("e"+b.ID), nil, []track{{Bytes: 1 << 20, SHA256: hashName("e" + b.ID)}}
			b.Pair, b.Waveform = e.ID, "/v1/waveforms/"+b.ID
			add(e)
		}
		add(b)
	}
	return lib
}

// Run with -v for the numbers. The limits only catch something far off.
func TestLargeSavedLibrary(t *testing.T) {
	for _, works := range []int{1000, 5000} {
		if works > 1000 && !testing.Verbose() {
			continue // slow under the race detector
		}
		dir := t.TempDir()
		c := waveClient(t, "", serveWave)
		c.shelf = largeLibrary(works)
		c.shelf.selectRecordings(false)
		if err := c.EnableDownloads(dir); err != nil {
			t.Fatal(err)
		}
		scope := accountScope(c.sessionAccount, true)
		start := time.Now()
		p := packCatalog(&c.shelf, scope)
		data := p.data
		packed := time.Since(start)
		var longest time.Duration
		for range 5 {
			c.mu.Lock()
			start = time.Now()
			if !c.commitCatalog(&c.shelf, p, c.accessRound.Load()) {
				t.Fatal("commit")
			}
			longest = max(longest, time.Since(start))
			c.mu.Unlock()
		}
		c.Disconnect()
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start = time.Now()
		local, err := OpenSaved(dir)
		opened := time.Since(start)
		if err != nil {
			t.Fatal(err)
		}
		start = time.Now()
		view := local.View()
		viewed := time.Since(start)
		runtime.GC()
		runtime.ReadMemStats(&after)
		t.Logf("%d books, %d editions: file %.1f MB, pack %v, longest lock %v, open %v, view %v (%.1f MB), %.1f MB in use", works, len(local.shelf.Items),
			float64(len(data))/1e6, packed, longest, opened, viewed, float64(len(view))/1e6, float64(after.HeapAlloc-before.HeapAlloc)/1e6)
		if len(local.shelf.Items) != works*3/2 || len(data) > works*4000 || longest > 2*time.Second {
			t.Fatal("too large or too slow")
		}
		local.Disconnect()
	}
}
