package mobile_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	ph "codes.noli/pagehound/mobile"
)

type serverView struct {
	PrivateLibrariesV1, Admin, Upload bool
	UploadOptions                     struct {
		DefaultPrivate bool
		UsedBytes      int64
		Destinations   []struct{ ID, Visibility, Name string }
	}
	Items []struct {
		ID, Title, Kind, Pair, Visibility, Library string
		Place                                      struct{ Seconds float64 }
	}
}

func (v serverView) destination(t *testing.T, name string) string {
	t.Helper()
	for _, d := range v.UploadOptions.Destinations {
		if d.Name == name {
			return d.ID
		}
	}
	t.Fatal("missing destination", name)
	return ""
}

// Run only through scripts/private_fixture.py. The fixture owns the ephemeral
// CA, server, mounted media, accounts and original file bytes.
func TestPrivateServer(t *testing.T) {
	root := os.Getenv("PAGEHOUND_PRIVATE_FIXTURE")
	if root == "" {
		t.Skip("requires disposable private library server")
	}
	if !strings.HasPrefix(filepath.Base(root), "ph-private-") || os.Getenv("SSL_CERT_FILE") != filepath.Join(root, "res/raw/testca.pem") {
		t.Fatal("expected private fixture")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	view := func(c *ph.Client) serverView {
		t.Helper()
		raw, err := c.OpenLibrary()
		check(err)
		v := readJSON[serverView](t, raw)
		if !v.PrivateLibrariesV1 || v.Admin {
			t.Fatal("expected negotiated, non-admin login")
		}
		return v
	}
	port, err := strconv.ParseUint(os.Getenv("PAGEHOUND_PRIVATE_PORT"), 10, 16)
	check(err)
	login := func(name string) *ph.Client {
		t.Helper()
		c, err := ph.Connect(fmt.Sprintf("127.0.0.1:%d", port), name, "synthetic-fixture", nil)
		check(err)
		t.Cleanup(c.Close)
		view(c)
		dir := t.TempDir()
		check(c.EnableDownloads(dir))
		ph.NewSessions(&memoryVault{}, dir).Remember(c)
		return c
	}
	alice, bob, solo, visitor, reader := login("alice"), login("bob"), login("solo"), login("visitor"), login("reader")
	if v := view(solo); len(v.Items) != 0 || len(v.UploadOptions.Destinations) != 1 || v.UploadOptions.Destinations[0].Visibility != "private" {
		t.Fatal("private-only account")
	}
	if v := view(visitor); v.Upload || len(v.UploadOptions.Destinations) != 0 || visitor.Uploader("/upload", nil) != nil {
		t.Fatal("visitor permissions")
	}
	if len(view(alice).UploadOptions.Destinations) != 3 || len(view(bob).UploadOptions.Destinations) != 2 {
		t.Fatal("named destination count")
	}
	former := view(login("former")).UploadOptions
	if len(former.Destinations) != 1 || former.Destinations[0].Visibility != "shared" ||
		former.DefaultPrivate != (os.Getenv("PAGEHOUND_DEFAULT_PRIVATE") == "True") {
		t.Fatal("losing private upload rights changed the server default")
	}
	upload := func(c *ph.Client, file, title, match, action string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, file))
		check(err)
		v := view(c)
		lib := v.destination(t, "Private")
		u := c.Uploader("/upload", nil)
		if u == nil {
			t.Fatal("no upload route")
		}
		defer u.Close()
		check(u.Begin(fmt.Sprintf(`[{"name":%q,"size":%d}]`, filepath.Base(file), len(data)), lib, false))
		check(u.Feed(data))
		_, err = u.Review()
		check(err)
		author := "Ada Bell"
		if strings.Contains(title, "Orchard") {
			author = "Mira Lane"
		}
		raw, err := u.Decide(title, author, lib)
		check(err)
		review := readJSON[struct {
			DecisionID, Library string
			Match               *struct {
				Name, Kind string
				Duplicate  bool
			}
		}](t, raw)
		if review.Library != lib || review.DecisionID == "" {
			t.Fatal("unreviewed destination")
		}
		if (match == "") != (review.Match == nil) || review.Match != nil && (review.Match.Name != "Household" || review.Match.Kind != match) {
			t.Fatalf("expected %q match for %s, got %+v", match, title, review.Match)
		}
		if action == "open_shared" {
			if review.Match == nil || !review.Match.Duplicate {
				t.Fatal("missing exact shared match")
			}
			if _, err := u.CommitDecision(review.DecisionID, "share"); err == nil {
				t.Fatal("attempted to publish a readable duplicate")
			}
		}
		id, err := u.CommitDecision(review.DecisionID, action)
		check(err)
		if id == "" {
			t.Fatal("missing item")
		}
		return id
	}
	hidden := upload(solo, "Lanterns.epub", "Lanterns", "", "keep_private")
	a := upload(alice, "Far Sound.epub", "Far Sound", "audio", "keep_private")
	v := view(alice)
	if v.UploadOptions.UsedBytes <= 0 || !strings.Contains(alice.View(), a) {
		t.Fatal("private book missing")
	}
	for _, other := range []*ph.Client{bob, reader, visitor} {
		view(other)
		for _, id := range []string{hidden, a, "Lanterns"} {
			if strings.Contains(other.View(), id) {
				t.Fatal("other reader saw private data")
			}
		}
	}
	b := upload(bob, "Second.epub", "Far Sound", "audio", "keep_private")
	view(bob)
	var sound string
	for _, book := range view(bob).Items {
		if book.ID == b {
			sound = book.Pair
		}
	}
	if sound == "" {
		t.Fatal("Bob's reciprocal pair was not resolved")
	}
	if bob.Change(sound, "analysis", "start", 0, 0, 0) == nil {
		t.Fatal("reader without analysis rights requested private analysis")
	}
	check(bob.Change(sound, "place", "", 9, 0, 0))
	raw, err := alice.PreviewSharing("share", a, "", v.destination(t, "Household"))
	check(err)
	p := readJSON[struct {
		DecisionID string
		CanConfirm bool
	}](t, raw)
	if !p.CanConfirm {
		t.Fatal("share unexpectedly blocked")
	}
	display := readJSON[object](t, raw)
	if !strings.Contains(display["Message"].(string), "Household") || display["Impact"] != nil {
		t.Fatal("expected the original server disclosure")
	}
	jacket, err := alice.SharingCover(p.DecisionID, a)
	check(err)
	if len(jacket) == 0 {
		t.Fatal("missing review artwork")
	}
	check(alice.ConfirmSharing(p.DecisionID))
	if view(alice).UploadOptions.UsedBytes != 0 {
		t.Fatal("quota was not released")
	}
	var paired, visible, retained bool
	for _, book := range view(bob).Items {
		if book.ID == sound && book.Place.Seconds == 9 {
			retained = true
		}
		if book.ID == a && book.Visibility == "shared" {
			visible = true
		}
		if book.ID == b && book.Pair == sound {
			paired = true
		}
	}
	if !retained {
		t.Error("lost listening position")
	}
	if !paired || !visible {
		t.Fatalf("after promotion visible=%v paired=%v", visible, paired)
	}
	upload(alice, "Return.mp3", "Return", "epub", "share")
	upload(reader, "Lanterns.epub", "Lanterns", "", "keep_private")
	view(reader)
	if !strings.Contains(reader.View(), "Lanterns") || strings.Contains(reader.View(), hidden) {
		t.Fatal("separate identical references")
	}
	borrower := login("borrower")
	before := view(borrower)
	if len(before.UploadOptions.Destinations) != 1 || before.UploadOptions.Destinations[0].Visibility != "private" {
		t.Fatal("expected a shared reader with only private upload rights")
	}
	opened := upload(borrower, "Far Sound.epub", "Far Sound", "epub", "open_shared")
	after := view(borrower)
	if opened != a || after.UploadOptions.UsedBytes != 0 || len(after.Items) != len(before.Items) {
		t.Fatal("opening an existing shared edition changed the library")
	}
	// Both audience revisions must be sent on this negotiated request. The
	// shared text was just promoted, while the mounted recording was not.
	check(borrower.Change(sound, "analysis", "start", 0, 0, 0))
	if _, err := os.Stat(filepath.Join(root, "Orchard.epub")); err == nil {
		// Exercise the same mixed series with one and several possible libraries.
		for _, owner := range []*ph.Client{login("orchard"), reader} {
			upload(owner, "Orchard.epub", "The Orchard", "", "keep_private")
			upload(owner, "household/Orchard Road/01.mp3", "Orchard Road", "audio", "keep_private")
		}
	}
}
