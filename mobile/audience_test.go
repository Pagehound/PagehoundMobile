package mobile

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"testing/synctest"
)

const privateAccount = account + `,"privateLibrariesV1":true,"upload":true,"download":true,"libraries":[{"id":"house","name":"Household","visibility":"shared"},{"id":"mine","name":"Private","visibility":"private"}],"uploadOptions":{"enabled":true,"usedBytes":123,"quotaBytes":456,"destinations":[{"id":"house","name":"Household","visibility":"shared"},{"id":"mine","name":"Private","visibility":"private"}]}`

func negotiated(t *testing.T, handler fixture) (*Client, *Sessions) {
	t.Helper()
	c, err := Connect("test.invalid", "alice", "fixture", fixture(func(path, body, token, span, tag string) (*Reply, error) {
		switch path {
		case "info":
			return ok("{" + account + `,"privateLibrariesV1":true}`)
		case "session":
			if !strings.Contains(body, `"capabilities":["privateLibrariesV1"]`) {
				t.Fatal("missing opt-in")
			}
			return ok("{" + privateAccount + `,"accessToken":"first","refreshToken":"rotate"}`)
		case "logout":
			return ok("{}")
		}
		return handler(path, body, token, span, tag)
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	testShelf(c)
	if err := json.Unmarshal([]byte("{"+privateAccount+"}"), &c.shelf); err != nil {
		t.Fatal(err)
	}
	a, e := c.shelf.find("a"), c.shelf.find("e")
	a.Visibility, a.Library, a.Title = "shared", "house", "Recording"
	e.Visibility, e.Library, e.Title, e.AudienceRevision = "private", "mine", "Secret", 2
	a.Contributors = []person{{"x", "A. Reader"}}
	e.Contributors = []person{{"y", "B. Reader"}}
	a.SeriesList = []series{{"s", "Sea", "1"}}
	e.SeriesList = []series{{"p", "Hidden", "2"}}
	a.Genres = []string{"Adventure"}
	e.Genres = []string{"Fantasy"}
	c.shelf.Collections = []collection{{ID: "c", Name: "My books", Items: []string{"e", "a"}}, {ID: "shared", Name: "Shared shelf", Shared: true, Items: []string{"a"}}}
	s := NewSessions(&testVault{}, t.TempDir())
	s.Remember(c)
	return c, s
}

func TestSessionCapabilitiesUpgradeAndCatalogRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, v := savedSession(t)
		walk, upgrades := 0, 0
		var c *Client
		tr := fixture(func(path, body, token, _, _ string) (*Reply, error) {
			switch path {
			case "info":
				return ok("{" + account + `,"privateLibrariesV1":true}`)
			case "session/capabilities":
				if token == "first" {
					return &Reply{Code: 401}, nil
				}
				if body != `{"capabilities":["privateLibrariesV1"]}` || token != "second" {
					t.Fatal("wrong opt-in", body)
				}
				upgrades++
				return ok("{" + privateAccount + "}")
			case "refresh":
				return ok("{" + account + `,"accessToken":"second","refreshToken":"next"}`)
			case "catalog":
				walk++
				if upgrades != 1 {
					t.Fatal("catalog before opt-in")
				}
				id, cursor := "live", ""
				if walk == 1 {
					id, cursor = "revoked", "next"
				}
				ed := edition{Kind: "epub", ID: id, LibraryID: "mine", Visibility: "private", Generation: "generation", Tracks: []track{{Bytes: 1, SHA256: strings.Repeat("a", 64)}}}
				return ok("{" + privateAccount + `,"snapshot":"s","cursor":"` + cursor + `","items":[` + encode(ed) + "]}")
			case "catalog?cursor=next":
				if c.shelf.find("revoked") != nil {
					t.Fatal("partial page published")
				}
				return &Reply{Code: 410}, nil
			}
			t.Fatal(path)
			return nil, invalid
		})
		for range 2 {
			var err error
			c, err = Restore(s, tr)
			if err != nil {
				t.Fatal(err)
			}
			view, err := c.OpenLibrary()
			if err != nil || c.shelf.find("live") == nil || c.shelf.find("live").Library != "mine" || strings.Contains(view, "revoked") || !strings.Contains(v.data, `"PrivateLibrariesV1":true`) || c.AccessChanged() {
				t.Fatal("incomplete catalog", view, err)
			}
			c.Disconnect()
		}
		if walk != 3 || upgrades != 1 {
			t.Fatal(walk, upgrades)
		}
	})
}

func TestLegacyNeverRequestsOrAcceptsPrivateData(t *testing.T) {
	c, err := Connect("test.invalid", "legacy", "fixture", fixture(func(path, body, _, _, _ string) (*Reply, error) {
		switch path {
		case "info":
			return ok("{" + account + "}")
		case "session":
			if strings.Contains(body, "capabilities") {
				t.Fatal("new API called on legacy server")
			}
			return ok("{" + account + `,"accessToken":"a","refreshToken":"r"}`)
		case "catalog":
			return ok("{" + account + `,"snapshot":"s","items":[{"id":"e","visibility":"private"}]}`)
		case "logout":
			return ok("{}")
		default:
			t.Fatal(path)
		}
		return nil, invalid
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Reload() != invalid || !c.AccessChanged() || len(c.shelf.Items) != 0 {
		t.Fatal("private row accepted")
	}
}

func TestProjectionBeforePairingAndSearch(t *testing.T) {
	c, _ := negotiated(t, func(path, _, _, _, _ string) (*Reply, error) {
		if path != "covers/a" {
			t.Fatal("hidden fallback", path)
		}
		return &Reply{Code: 404}, nil
	})
	rows := func(kind, group, query, format, branch, scope string) []tile {
		var got []tile
		if err := json.Unmarshal([]byte(c.BrowseScoped(kind, group, query, format, "", "", branch, scope)), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, tc := range []struct{ kind, group, q, format, branch, scope, id string }{
		{"Books", "", "", "both", "", "", "e"},
		{"Books", "", "", "missing_epub", "", "shared", "a"},
		{"Books", "", "", "missing_audio", "", "private", "e"},
		{"Books", "", "secret", "", "", "shared", ""},
		{"Books", "", "", "both", "house", "", ""},
		{"Books", "", "", "", "house", "", "a"},
		{"Authors", "", "", "", "", "shared", "x"},
		{"Series", "", "", "", "", "private", "p"},
		{"Genres", "", "", "", "", "shared", "adventure"},
		{"Collections", "c", "", "", "", "private", "e"},
		{"Collections", "shared", "", "", "", "private", ""},
		{"Collections", "c", "", "", "", "shared", "a"},
	} {
		got := rows(tc.kind, tc.group, tc.q, tc.format, tc.branch, tc.scope)
		if tc.id == "" && len(got) != 0 || tc.id != "" && (len(got) != 1 || got[0].ID != tc.id) {
			t.Errorf("%+v -> %+v", tc, got)
		}
	}
	for _, kind := range []string{"Authors", "Genres", "Series", "Collections"} {
		for _, r := range rows(kind, "", "", "", "", "shared") {
			if r.Count != 1 || len(r.Covers) != 1 || r.Covers[0] != "a" {
				t.Fatal("wrong scoped artwork", kind, r)
			}
		}
	}
	if _, err := c.CoverScoped("a", "", "shared"); err != missing {
		t.Fatal(err)
	}
	copy := *c.shelf.find("e")
	copy.ID, copy.Pair, copy.Library, copy.Visibility, copy.Title = "copy", "", "house", "shared", "Public"
	copy.Place.Revision = 99
	c.shelf.byID["copy"] = len(c.shelf.Items)
	c.shelf.Items = append(c.shelf.Items, copy)
	if got := rows("Books", "", "", "", "", ""); len(got) != 1 || got[0].ID != "e" {
		t.Fatal(got)
	}
	if got := rows("Books", "", "public", "", "", "shared"); len(got) != 1 || got[0].ID != "copy" {
		t.Fatal(got)
	}
	if c.shelf.find("e").Place.Revision == 99 || c.shelf.find("e").Pair != "a" {
		t.Fatal("projection changed authoritative place")
	}
}

func TestRevokeAndReclaimOnlyOriginalAccount(t *testing.T) {
	c, sessions := negotiated(t, func(_, _, _, _, _ string) (*Reply, error) { return &Reply{Code: 403}, nil })
	dir := sessions.dir
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s := c.cache.Load()
	b := *c.shelf.find("a")
	if err := os.MkdirAll(s.path("a"), 0700); err != nil {
		t.Fatal(err)
	}
	for i, tr := range b.Tracks {
		if err := os.WriteFile(trackPath(s.path("a"), i), make([]byte, tr.Bytes), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.Books["a"] = snapshot(b, c.shelf.find("e"), 15)
	if err := c.rememberPlace(b, place{Seconds: 21}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Audio("a", b.Generation, 0, 0, 1); err != nil {
		t.Fatal(err)
	}
	c.shelf.snapshot = "snap"
	c.CheckLibraryAccess()
	if !c.AccessChanged() || CanOpenDownloads(dir) || c.Browse("Books", "", "", "", "", "", "") != "[]" {
		t.Fatal("access not fenced")
	}
	if _, err := c.Audio("a", b.Generation, 0, 0, 1); err == nil {
		t.Fatal("saved audio survived revoke")
	}
	next := library{PrivateLibrariesV1: true, Download: true, byID: map[string]int{}}
	if err := c.refreshDownloads(&next); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path("a")); !os.IsNotExist(err) {
		t.Fatal("revoked media still present")
	}
	if UnsyncedCount(dir) != 1 {
		t.Fatal("lost place")
	}
	c.Disconnect()
	bob, _ := negotiated(t, nil)
	bob.login.UserID = "bob"
	if err := bob.EnableDownloads(dir); err != nil || bob.hasPending("a") || strings.Contains(bob.Downloads(""), "0:00:21") {
		t.Fatal("cross-account leak", err)
	}
	bob.Disconnect()
	alice, _ := negotiated(t, nil)
	if err := alice.EnableDownloads(dir); err != nil || !strings.Contains(alice.Downloads(""), "0:00:21") {
		t.Fatal("original place lost", err, alice.Downloads(""))
	}
}

func TestUpgradeAndPromotionKeepOfflinePlace(t *testing.T) {
	legacy := testClient(t, nil)
	testShelf(legacy)
	dir := t.TempDir()
	if err := legacy.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s := legacy.cache.Load()
	b := *legacy.shelf.find("e")
	b.Tracks = []track{{Bytes: 8, SHA256: strings.Repeat("e", 64)}}
	if err := os.MkdirAll(s.path("e"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trackPath(s.path("e"), 0), make([]byte, b.Tracks[0].Bytes), 0600); err != nil {
		t.Fatal(err)
	}
	s.Books["e"] = snapshot(b, legacy.shelf.find("a"), b.Tracks[0].Bytes)
	if err := legacy.rememberPlace(b, place{Paragraph: 5}, ""); err != nil {
		t.Fatal(err)
	}
	before := s.Scope
	legacy.Disconnect()
	next, _ := negotiated(t, nil)
	next.shelf.find("e").Tracks = b.Tracks
	if err := next.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s = next.cache.Load()
	if s.Scope == before || s.Pending["e"].Device.Paragraph != 5 || s.Books["e"].Book.Visibility != "private" || !s.complete(b) {
		t.Fatal("failed to migrate")
	}
	original := s.Pending["e"]
	ed := next.shelf.find("e")
	ed.Visibility, ed.Library, ed.AudienceRevision = "shared", "house", 3
	if err := next.refreshDownloads(&next.shelf); err != nil {
		t.Fatal(err)
	}
	if s.Pending["e"].Pair != original.Pair || s.Pending["e"].PairRevision != original.PairRevision || s.Books["e"].Book.Visibility != "shared" || !s.complete(b) {
		t.Fatal("lost after promotion")
	}
	local, err := OpenDownloads(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	if local.shelf.find("e").Place.Paragraph != 5 || local.BrowseScoped("Books", "", "", "", "", "", "", "private") != "[]" {
		t.Fatal("wrong offline projection")
	}
}

func TestPrivatePairReplacementAndMetadataRevisions(t *testing.T) {
	var calls int
	c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
		if path != "change" {
			t.Fatal(path)
		}
		calls++
		var v fields
		if json.Unmarshal([]byte(body), &v) != nil || v["audienceRevision"] != float64(2) {
			t.Fatal("missing audience revision", body)
		}
		if v["kind"] == "join" && (v["other"] != "paired" || v["otherAudienceRevision"] != float64(5)) {
			t.Fatal("incorrect companion revision", body)
		}
		return &Reply{Code: 409}, nil
	})
	c.shelf.Manage = false
	c.shelf.Metadata = true
	if c.Manage("metadata", "e", `{"title":"Test"}`, "", 0) != conflict {
		t.Fatal("metadata")
	}
	c.shelf.byID["paired"] = len(c.shelf.Items)
	c.shelf.Items = append(c.shelf.Items, edition{ID: "paired", Kind: "audio", Visibility: "shared", Pair: "shared", AudienceRevision: 5})
	if err := c.Change("e", "join", "paired", 0, 0, 0); err != conflict || calls != 2 {
		t.Fatal("private replacement did not reach server", err, calls)
	}
}

func TestPruneRevokedArtworkWithoutRemovingVisiblePortrait(t *testing.T) {
	c, sessions := negotiated(t, nil)
	if err := c.EnableDownloads(sessions.dir); err != nil {
		t.Fatal(err)
	}
	cover, fallback := c.Picture("e", false), c.Picture("a", false)
	private, shared := c.Picture("y", true), c.Picture("x", true)
	for _, picture := range []*CachedPicture{cover, fallback, private, shared} {
		picture.Store([]byte("test"))
	}
	c.shelf.Items = c.shelf.Items[:1]
	delete(c.shelf.byID, "e")
	c.shelf.find("a").Pair = ""
	if err := c.refreshDownloads(&c.shelf); err != nil {
		t.Fatal(err)
	}
	for _, picture := range []*CachedPicture{cover, fallback, private} {
		if _, err := os.Stat(picture.path()); !os.IsNotExist(err) {
			t.Fatal("withdrawn artwork remained on disk")
		}
	}
	if string(shared.Read()) != "test" {
		t.Fatal("unrelated artwork was removed")
	}
}

func TestAnalysisUsesBothAudienceRevisions(t *testing.T) {
	for _, tc := range []struct {
		id, op     string
		own, other int64
	}{
		{"e", "start", 2, 0}, // mounted companion
		{"a", "again", 5, 2},
		{"e", "pause", 2, 5},
	} {
		t.Run(tc.op, func(t *testing.T) {
			calls := 0
			c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
				var req fields
				if path != "change" || json.Unmarshal([]byte(body), &req) != nil ||
					req["kind"] != "analysis" || req["item"] != tc.id || req["action"] != tc.op ||
					req["audienceRevision"] != float64(tc.own) || req["otherAudienceRevision"] != float64(tc.other) {
					t.Fatal("incorrect analysis edit", path, body)
				}
				calls++
				return &Reply{Code: 409}, nil
			})
			b := c.shelf.find(tc.id)
			b.AudienceRevision = tc.own
			c.shelf.find(b.Pair).AudienceRevision = tc.other
			if err := c.Change(tc.id, "analysis", tc.op, 0, 0, 0); err != conflict || calls != 1 {
				t.Fatal("analysis did not use the displayed pair", calls, err)
			}
		})
	}
}

func TestPrivateAnalysisCannotBeRequested(t *testing.T) {
	for _, private := range []string{"a", "e"} {
		calls := 0
		c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
			calls++
			return &Reply{Code: 409}, nil
		})
		c.shelf.Analyze = false
		for i := range c.shelf.Items {
			row := &c.shelf.Items[i]
			row.Visibility, row.MapID = "shared", ""
			if row.ID == private {
				row.Visibility = "private"
			}
		}
		for _, id := range []string{"a", "e"} {
			for _, op := range []string{"start", "again", "approve", "retry", "pause", "cancel"} {
				if err := c.Change(id, "analysis", op, 0, 0, 0); err != denied || calls != 0 {
					t.Fatal("private request reached server", id, op, err)
				}
			}
		}
		if help := c.NarrationHelp("e"); !strings.Contains(help, "permission") {
			t.Fatal(help)
		}
		c.shelf.find(private).Visibility = "shared"
		if err := c.Change("e", "analysis", "start", 0, 0, 0); err != conflict || calls != 1 {
			t.Fatal("shared request blocked", err)
		}
	}
}

func TestPollRejectsJobFromChangedAudience(t *testing.T) {
	c, _ := negotiated(t, func(path, _, _, _, _ string) (*Reply, error) {
		return ok(`{"id":"e","generation":"genE","pair":"a","pairRevision":4,"audienceRevision":3,"analysis":{"id":"new","state":"running"}}`)
	})
	if err := c.Poll("e"); err != conflict || c.shelf.find("e").Analysis != nil || c.shelf.find("a").Analysis != nil {
		t.Fatal("accepted stale job", err)
	}
}

func stagePairedPlace(t *testing.T, c *Client, dir string, uncertain bool) localPlace {
	t.Helper()
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s := c.cache.Load()
	b, mate := *c.shelf.find("a"), c.shelf.find("e")
	if err := os.MkdirAll(s.path(b.ID), 0700); err != nil {
		t.Fatal(err)
	}
	for i, tr := range b.Tracks {
		if err := os.WriteFile(trackPath(s.path(b.ID), i), make([]byte, tr.Bytes), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.Books[b.ID] = snapshot(b, mate, 15)
	device := place{Seconds: 19}
	var request string
	if uncertain {
		request = reconciliation(b, *mate, device)
	}
	if err := c.rememberPlace(b, device, request); err != nil {
		t.Fatal(err)
	}
	return s.Pending[b.ID]
}

func TestPendingPlaceCannotFollowAReplacement(t *testing.T) {
	for _, choice := range []string{"device", "retry"} {
		for _, change := range []string{"id", "generation", "pair revision", "removed"} {
			t.Run(choice+"/"+change, func(t *testing.T) {
				c, sessions := negotiated(t, func(path, _, _, _, _ string) (*Reply, error) {
					t.Fatal("cross-format replay reached server", path)
					return nil, invalid
				})
				before := stagePairedPlace(t, c, sessions.dir, choice == "retry")
				stale := reviewFor(c, "a")
				b, mate := c.shelf.find("a"), c.shelf.find("e")
				switch change {
				case "id":
					// A different reference can have exactly the same bytes.
					delete(c.shelf.byID, mate.ID)
					mate.ID, b.Pair = "copy", "copy"
					c.shelf.byID[mate.ID] = 1
				case "generation":
					mate.Generation = "changed"
				case "pair revision":
					b.PairRevision++
				case "removed":
					b.Pair, mate.Pair = "", ""
				}
				if err := c.refreshDownloads(&c.shelf); err != nil {
					t.Fatal(err)
				}
				fresh := reviewFor(c, "a")
				if fresh == "" || fresh == stale || !strings.Contains(c.Downloads(""), `"PairChanged":true`) || c.interrupted("a") {
					t.Fatal("missing hold", c.Downloads(""))
				}
				if c.ResolveDownload("a", choice, stale) == nil || c.ResolveDownload("a", choice, fresh) != conflict {
					t.Fatal("replayed held edit")
				}
				if got := c.cache.Load().Pending["a"]; encode(got) != encode(before) {
					t.Fatal("changed held observation")
				}
			})
		}
	}
}

func TestPromotionNeedsFreshReviewForEitherAudience(t *testing.T) {
	for _, id := range []string{"a", "e"} {
		t.Run(id, func(t *testing.T) {
			var catalog, sent string
			c, sessions := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
				switch path {
				case "change":
					if sent != "" {
						t.Fatal("duplicate save")
					}
					sent = body
					return ok(`{"revision":1,"place":{"seconds":19,"revision":1}}`)
				case "catalog":
					return ok(catalog)
				}
				t.Fatal(path)
				return nil, invalid
			})
			c.shelf.find("e").Tracks = []track{{Bytes: 8, SHA256: strings.Repeat("e", 64)}}
			before := stagePairedPlace(t, c, sessions.dir, true)
			stale := reviewFor(c, "a")
			c.shelf.find(id).AudienceRevision++
			if err := c.EnableDownloads(sessions.dir); err != nil {
				t.Fatal(err)
			}
			fresh := reviewFor(c, "a")
			if fresh == "" || stale == fresh || !strings.Contains(c.Downloads(""), `"AudienceChanged":true`) ||
				strings.Contains(c.Downloads(""), `"PairChanged":true`) {
				t.Fatal("failed to invalidate the old review", c.Downloads(""))
			}
			if c.ResolveDownload("a", "device", stale) == nil || c.ResolveDownload("a", "retry", fresh) == nil || sent != "" {
				t.Fatal("replayed old audience")
			}
			catalog = "{" + privateAccount + `,"snapshot":"promoted","items":` + encode(c.shelf.Items) + "}"
			if err := c.ResolveDownload("a", "device", fresh); err != nil || sent == before.Request ||
				!strings.Contains(sent, `"seconds":19`) || !strings.Contains(sent, `"mapId":""`) || UnsyncedCount(sessions.dir) != 0 {
				t.Fatal("lost freshly reviewed place", err, sent)
			}
		})
	}
}
