package mobile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPlaybackLosingNetwork(t *testing.T) {
	dir := t.TempDir()
	var cat, exact string
	connected := false
	saves := 0
	c := testClient(t, func(path, body, _, _, tag string) (*Reply, error) {
		switch path {
		case "change":
			saves++
			if exact == "" {
				exact = body
			}
			if saves <= 3 && body != exact {
				t.Fatal("request changed")
			}
			if !connected {
				return nil, offline
			}
			if saves == 3 {
				return ok(`{"revision":2,"place":{"seconds":3,"revision":2}}`)
			}
			if !strings.Contains(body, `"seconds":64`) || !strings.Contains(body, `"base":2`) {
				t.Fatal("wrong latest place", body)
			}
			return ok(`{"revision":3,"place":{"seconds":64,"revision":3}}`)
		case "catalog":
			return ok(cat)
		}
		return &Reply{Code: 404}, nil
	})
	testShelf(c)
	b := c.shelf.find("a")
	b.Pair = ""
	b.Follow = "ask"
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s := c.cache.Load()
	if err := os.MkdirAll(s.path("a"), 0700); err != nil {
		t.Fatal(err)
	}
	for i, tr := range b.Tracks {
		if err := os.WriteFile(trackPath(s.path("a"), i), make([]byte, tr.Bytes), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.Books["a"] = snapshot(*b, nil, 15)
	for _, at := range []float64{3, 18, 33, 48, 64} {
		track := 0
		if at >= 30 {
			track = 1
		}
		if _, err := c.Audio("a", "genA", track, 0, 1); err != nil {
			t.Fatal(err)
		}
		if err := c.Playback("a", 0, at, ""); err != nil || !c.CanLeaveLibrary() {
			t.Fatal("interrupted", err)
		}
	}
	if saves != 2 || s.Pending["a"].Device.Seconds != 64 || s.Pending["a"].Request != exact || !s.Pending["a"].Later || c.shelf.find("a").Place.Seconds != 0 {
		t.Fatal("lost server or device position")
	}
	var view library
	if json.Unmarshal([]byte(c.View()), &view) != nil || view.Items[0].Place.Seconds != 64 {
		t.Fatal("wrong player position")
	}
	connected = true
	v := *b
	v.Place = place{Revision: 2, Seconds: 3}
	cat = "{" + account + `,"snapshot":"current","download":true,"items":[` + encode(v) + "]}"
	token := reviewFor(c, "a")
	if err := c.ResolveDownload("a", "retry", token); err != nil {
		t.Fatal(err)
	}
	if UnsyncedCount(dir) != 1 || s.Pending["a"].Device.Seconds != 64 || s.Pending["a"].Request != "" {
		t.Fatal("lost later movement")
	}
	if c.ResolveDownload("a", "server", token) == nil {
		t.Fatal("accepted stale decision")
	}
	v.Place = place{Revision: 3, Seconds: 64}
	cat = "{" + account + `,"snapshot":"next","download":true,"items":[` + encode(v) + "]}"
	if err := c.ResolveDownload("a", "device", reviewFor(c, "a")); err != nil || UnsyncedCount(dir) != 0 {
		t.Fatal("sync", err)
	}
}

func TestInterruptedSwitch(t *testing.T) {
	dir := t.TempDir()
	c := testClient(t, func(path, body, token, span, tag string) (*Reply, error) { return nil, offline })
	testShelf(c)
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s := c.cache.Load()
	b := c.shelf.find("a")
	if err := os.MkdirAll(s.path("a"), 0700); err != nil {
		t.Fatal(err)
	}
	for i, tr := range b.Tracks {
		if err := os.WriteFile(trackPath(s.path("a"), i), make([]byte, tr.Bytes), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.Books["a"] = snapshot(*b, nil, 15)
	s.Pending["a"] = localPlace{Device: place{Seconds: 5}}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	other := testClient(t, nil)
	testShelf(other)
	other.origin = "https://other.invalid"
	other.Close()
	if err := other.EnableDownloads(dir); err != denied || UnsyncedCount(dir) != 1 || !s.owns() {
		t.Fatal("cancelled login took ownership", err)
	}
	if err := os.Mkdir(filepath.Join(s.root, "index.new"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenDownloads(dir); err != storageError || c.AccessEnded() || !s.owns() {
		t.Fatal("failed open took ownership", err)
	}
	if err := c.Playback("a", 0, 10, ""); err == nil || c.CanLeaveLibrary() || UnsyncedCount(dir) != 1 {
		t.Fatal("lost final save", err)
	}
}

func TestStorageRecovery(t *testing.T) {
	for _, mode := range []string{"corrupt", "login", "refresh", "expiry"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			c := testClient(t, nil)
			testShelf(c)
			if err := c.EnableDownloads(dir); err != nil {
				t.Fatal(err)
			}
			s := c.cache.Load()
			s.Pending["a"] = localPlace{Device: place{Seconds: 5}}
			if err := s.save(); err != nil {
				t.Fatal(err)
			}
			if mode == "corrupt" {
				if err := os.WriteFile(filepath.Join(s.root, "index"), []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Mkdir(filepath.Join(s.root, "index.new"), 0700); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "expiry":
				c.lockDownloads()
				if !c.AccessEnded() || UnsyncedCount(dir) != 1 {
					t.Fatal("expiry erased edits")
				}
			case "refresh":
				if err := c.refreshDownloads(&c.shelf); err != nil || !c.StoragePaused() {
					t.Fatal(err)
				}
			default:
				if err := c.EnableDownloads(dir); err != nil || !c.StoragePaused() {
					t.Fatal(err)
				}
			}
			if _, err := OpenDownloads(dir); err == nil {
				t.Fatal("opened locked storage")
			}
			if mode != "expiry" {
				if data, err := c.localRange(*c.shelf.find("a"), 0, 0, 1); data != nil || err != nil || c.AccessEnded() {
					t.Fatal("stream blocked", err)
				}
			}
			if mode == "refresh" || mode == "expiry" {
				if err := os.Remove(filepath.Join(s.root, "index.new")); err != nil {
					t.Fatal(err)
				}
				recovered, err := readStore(dir)
				if err != nil || !recovered.Locked || recovered.Pending["a"].Device.Seconds != 5 {
					t.Fatal("quarantine", err)
				}
			}
			if err := c.EraseDownloads(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAccessAndStaleQueue(t *testing.T) {
	c := testClient(t, nil)
	testShelf(c)
	dir := t.TempDir()
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s := c.cache.Load()
	s.Manual["timing:e"] = true
	s.wifi = true
	s.idle = true
	s.Settings.Audio = true
	c.shelf.find("e").Pair = ""
	c.shelf.find("a").Pair = ""
	if err := s.refresh(&c.shelf); err != nil || len(s.Manual) != 0 {
		t.Fatal("obsolete manual work", err)
	}
	a := s.next(&c.shelf)
	s.Manual["timing:e"] = true
	if a == nil || s.next(&c.shelf) != a {
		t.Fatal("interrupted auto")
	}
	s.deadline.Store(time.Now().Unix() - 1)
	if !c.AccessEnded() {
		t.Fatal("playback allowed after expiry")
	}
	for _, mode := range []string{"migration", "listening", "held"} {
		b := edition{ID: "e"}
		switch mode {
		case "migration":
			b.MigrationHeld = true
		case "listening":
			b.ListeningHeld = true
		case "held":
			b.Held = []hold{{ID: "held"}}
		}
		if snapshot(b, nil, 0).Book.unheld(edition{}) {
			t.Fatal(mode)
		}
	}
}

func TestSessionAndRouteDenial(t *testing.T) {
	for _, deniedRefresh := range []bool{true, false} {
		c := testClient(t, func(path, body, token, _, _ string) (*Reply, error) {
			if path == "refresh" && !deniedRefresh {
				return ok("{" + account + `,"accessToken":"second","refreshToken":"new"}`)
			}
			if path == "refresh" || token == "first" && path != "logout" {
				return &Reply{Code: 401}, nil
			}
			return &Reply{Code: 403}, nil
		})
		testShelf(c)
		if err := c.EnableDownloads(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		_, err := c.request("/v1/manage", "{}", "", "", 128)
		want := denied
		if deniedRefresh {
			want = expired
		}
		if err != want || c.Closed() != deniedRefresh || c.AccessEnded() != deniedRefresh {
			t.Fatalf("refresh denied %v, err %v, closed %v", deniedRefresh, err, c.Closed())
		}
	}
}

func TestServerToolVisibility(t *testing.T) {
	c := testClient(t, nil)
	s := &c.shelf
	s.NativeManage = true
	if c.ServerToolsTitle() != "" {
		t.Fatal("reader")
	}
	for _, flag := range []*bool{&s.Upload, &s.Convert, &s.Invite, &s.Install, &s.Admin} {
		*flag = true
		want := "Library tools"
		if s.Admin {
			want = "Administration"
		}
		if c.ServerToolsTitle() != want {
			t.Fatal("missing", want)
		}
		*flag = false
		if c.ServerToolsTitle() != "" {
			t.Fatal("revoked")
		}
	}
	s.Admin, s.Upload = true, true
	if c.ServerToolsTitle() != "Administration" {
		t.Fatal("mixed")
	}
	s.NativeManage = false
	if c.ServerToolsTitle() != "" {
		t.Fatal("legacy")
	}
	s.NativeManage = true
	c.cache.Store(&store{local: true})
	if c.ServerToolsTitle() != "" {
		t.Fatal("offline")
	}
}

func TestBitrateChoices(t *testing.T) {
	for _, initial := range []string{"source", "96"} {
		for _, selected := range []string{"", "source", "96"} {
			want := selected
			if want == "" {
				want = initial
			}
			payload := panel{Revision: "v1", Sections: []group{{Actions: []operation{{ID: "conversion", Label: "Save", Fields: []input{{Key: "bitrate", Label: "Bitrate", Kind: "choice", Value: initial, Required: true, Choices: []option{{"source", "Match source"}, {"96", "96 kb/s"}}}}}}}}}
			c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
				if path != "manage" {
					t.Fatal(path)
				}
				if strings.Contains(body, `"action"`) && !strings.Contains(body, `"bitrate":"`+want+`"`) {
					t.Fatal("coerced bitrate", body)
				}
				return ok(encode(payload))
			})
			c.shelf.Admin, c.shelf.NativeManage = true, true
			if _, err := c.OpenTools("/admin"); err != nil {
				t.Fatal(err)
			}
			raw, err := c.Management("/admin", "", "")
			var form panel
			if err != nil || json.Unmarshal([]byte(raw), &form) != nil {
				t.Fatal(err)
			}
			a := form.Sections[0].Actions[0]
			if a.Fields[0].Value != initial || a.Fields[0].Choices[0].Label != "Match source" {
				t.Fatal("lost choices")
			}
			if _, err = c.Management("/admin", a.ID, `{"bitrate":"bad"}`); err == nil {
				t.Fatal("unexpected choice")
			}
			fields := map[string]string{}
			if selected != "" {
				fields["bitrate"] = selected
			}
			if _, err = c.Management("/admin", a.ID, encode(fields)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestUnconfirmedManualPlace(t *testing.T) {
	for _, action := range []string{"finish", "reset", "return", "finishBoth", "resetBoth"} {
		t.Run(action, func(t *testing.T) {
			var accepted string
			deliveries := 0
			c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
				if path != "change" {
					t.Fatalf("unexpected %s", path)
				}
				if accepted == "" {
					accepted = body
				}
				if accepted != body {
					t.Fatal("duplicate action")
				}
				deliveries++
				return nil, offline
			})
			testShelf(c)
			if action == "reset" {
				c.shelf.find("a").Pair = ""
				c.shelf.find("e").Pair = ""
			}
			c.shelf.find("a").Previous = &prior{Place: place{Revision: 4}}
			if err := c.Manage(action, "a", "", "", 4); err == nil || deliveries != 2 || !c.NeedsReload() || c.CanLeaveLibrary() {
				t.Fatal(err, deliveries)
			}
			if err := c.Playback("a", 0, 15, ""); err != conflict || deliveries != 2 {
				t.Fatal("wrote past unconfirmed action", err)
			}
		})
	}
}

func savedPair(t *testing.T, c *Client, dir string) *store {
	t.Helper()
	testShelf(c)
	e := c.shelf.find("e")
	e.Tracks = []track{{Bytes: 4}}
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s := c.cache.Load()
	for _, b := range c.shelf.Items {
		if err := os.MkdirAll(s.path(b.ID), 0700); err != nil {
			t.Fatal(err)
		}
		for i, tr := range b.Tracks {
			if err := os.WriteFile(trackPath(s.path(b.ID), i), make([]byte, tr.Bytes), 0600); err != nil {
				t.Fatal(err)
			}
		}
		s.Books[b.ID] = snapshot(b, c.shelf.find(b.Pair), 0)
	}
	s.Maps["e"] = savedMap{ID: "m", Audio: "a", EbookGeneration: "genE", AudioGeneration: "genA"}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if !c.HasDownloads() {
		t.Fatal("saved editions missing")
	}
	return s
}

func TestSeparateAndFailedOfflineWrite(t *testing.T) {
	dir := t.TempDir()
	c := testClient(t, func(path, body, _, _, _ string) (*Reply, error) {
		if path != "change" || !strings.Contains(body, `"mode":"apart"`) {
			t.Fatal(path)
		}
		return ok(`{"revision":8,"otherRevision":9}`)
	})
	s := savedPair(t, c, dir)
	if !c.CanFollow("e") {
		t.Fatal("fixture cannot follow")
	}
	if err := c.Change("e", "follow", "apart", 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	local, err := OpenDownloads(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	if local.CanFollow("e") || local.shelf.find("e").FollowRevision != 8 || local.shelf.find("a").FollowRevision != 9 || local.shelf.find("a").Follow != "apart" || local.shelf.find("e").MapID == "" {
		t.Fatal("stale mode")
	}
	if err := os.Mkdir(filepath.Join(s.root, "index.new"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := local.Playback("a", 1, 18, ""); err != storageError || local.CanLeaveLibrary() || UnsyncedCount(dir) != 0 {
		t.Fatal("discarded write error", err)
	}
	if err := local.Change("e", "place", "", 0, 0, 2); err != storageError {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.root, "index.new")); err != nil {
		t.Fatal(err)
	}
	if err := local.Playback("a", 0, 19, ""); err != nil || !local.FailedPlace("a") {
		t.Fatal("stale observation cleared a loss", err)
	}
	if err := local.Playback("a", 1, 20, ""); err != nil || local.FailedPlace("a") || !local.FailedPlace("e") || local.CanLeaveLibrary() {
		t.Fatal("cleared wrong edition", err)
	}
	if err := local.Change("e", "place", "", 0, 0, 3); err != nil || !local.CanLeaveLibrary() || UnsyncedCount(dir) != 2 {
		t.Fatal("not recovered", err)
	}
}

func TestStoragePreparationFailure(t *testing.T) {
	for _, same := range []bool{true, false} {
		dir := t.TempDir()
		c := testClient(t, nil)
		original := savedPair(t, c, dir)
		d := testClient(t, nil)
		testShelf(d)
		if !same {
			d.origin = "https://other.invalid"
		}
		if err := d.StorageUnavailable(dir); err != nil || !d.StoragePaused() || d.HasDownloads() || original.owns() {
			t.Fatal(err)
		}
		if _, err := OpenDownloads(dir); err == nil {
			t.Fatal("opened after failed preparation")
		}
		if (SavedCount(dir) == 2) != same {
			t.Fatal("wrong account retention")
		}
		if err := d.EraseDownloads(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(storeRoot(dir)); !os.IsNotExist(err) {
			t.Fatal("missed purge")
		}
	}
}
