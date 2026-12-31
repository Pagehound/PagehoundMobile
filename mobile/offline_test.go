package mobile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTrackIdentity(t *testing.T) {
	data := make([]byte, 524307)
	for i := range data {
		data[i] = byte(i % 251)
	}
	h := newDigest(int64(len(data)))
	addBlock(h, data[:blockSize])
	addBlock(h, data[blockSize:])
	if fmt.Sprintf("%x", h.Sum(nil)) != "7b934e1e04e979d3d3835582dcb3569d41faf47647490c425aa9a767d01d2a2e" {
		t.Fatal("Pagehound track identity")
	}
}
func pump(t *testing.T, c *Client, wifi, charging, idle bool) {
	t.Helper()
	for n := 0; n < 100; n++ {
		if !c.RunDownloads(wifi, charging, idle) {
			return
		}
	}
	t.Fatal("queue did not drain")
}
func TestIsolatedDownloads(t *testing.T) {
	if os.Getenv("PAGEHOUND_LIBRARY_FIXTURE") != "1" {
		t.Skip("synthetic library only")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	open := func(name string) *Client {
		t.Helper()
		client, err := Connect("127.0.0.1:29432", name, "synthetic-fixture", nil)
		check(err)
		t.Cleanup(client.Close)
		check(client.Reload())
		check(client.EnableDownloads(dir))
		return client
	}
	c := open("reader")
	var a, e edition
	for _, b := range c.shelf.Items {
		if b.Title == "Bracken" {
			if b.Kind == "epub" {
				e = b
			} else {
				a = b
			}
		}
	}
	if a.ID == "" || e.MapID == "" {
		t.Fatal("missing fixture")
	}
	s := c.cache.Load()
	if s.Settings != (policy{true, false, true}) {
		t.Fatal("defaults")
	}
	pump(t, c, false, true, true)
	if len(s.Books) != 0 {
		t.Fatal("metered auto")
	}
	pump(t, c, true, true, true)
	if s.Books[e.ID].Book.ID == "" || s.Books[a.ID].Book.ID != "" || len(s.Maps) != 0 {
		t.Fatal(c.Downloads(e.ID))
	}
	// Only the EPUB has been saved so far, despite the online pairing.
	c.Close()
	saved, err := OpenSaved(dir)
	check(err)
	// The list shows both, but only the saved one opens.
	rows := saved.shelf.browse("Books", "", "Bracken", "", "", "", "")
	if len(rows) != 1 || !rows[0].HasEbook || !rows[0].HasAudio || !saved.shelf.find(e.ID).Stored || saved.shelf.find(a.ID).Stored {
		t.Fatal("offline formats", rows)
	}
	saved.Close()
	c = open("reader")
	s = c.cache.Load()
	check(c.Download(a.ID, true))
	pump(t, c, false, false, false)
	if s.Books[a.ID].Book.ID == "" || len(s.Maps) != 0 {
		t.Fatal(c.Downloads(e.ID))
	}
	pump(t, c, true, false, true)
	pump(t, c, true, true, false)
	if len(s.Maps) != 0 {
		t.Fatal("auto timing while busy or unplugged")
	}
	pump(t, c, true, true, true)
	if s.Maps[e.ID].ID != e.MapID {
		t.Fatal(c.Downloads(e.ID))
	}
	check(c.Download(e.ID, false))
	pump(t, c, true, true, true)
	if s.Books[e.ID].Book.ID != "" || len(s.Maps) != 0 {
		t.Fatal("removal suppression")
	}
	for _, kind := range []string{"epub", "audio", "timing"} {
		check(c.SetAutomatic(kind, false))
	}
	check(c.Download(e.ID, true))
	pump(t, c, false, false, false)
	check(c.Download(timingPrefix+e.ID, true))
	pump(t, c, false, false, false)
	index, err := os.ReadFile(filepath.Join(s.root, "index"))
	check(err)
	if bytes.Contains(index, []byte(c.sessionInfo().AccessToken)) || bytes.Contains(index, []byte("127.0.0.1")) {
		t.Fatal("credential in index")
	}
	c.Close()
	local, err := OpenSaved(dir)
	check(err)
	if !local.Offline() || local.sessionInfo().AccessToken != "" {
		t.Fatal("unexpected login")
	}
	defer local.Close()
	if related := local.Related(e.ID); !strings.Contains(related, "More in Salt Coast") || !strings.Contains(related, "Sea Glass") || strings.Contains(related, "Bracken") {
		t.Fatal("offline suggestions", related)
	}
	if data, err := local.Cover(e.ID); err != nil || len(data) == 0 {
		t.Fatal("no offline cover", err)
	}
	if _, err = local.Section(e.ID, 0); err != nil || local.Cue(a.ID, 9) != 2 {
		t.Fatal("offline cue", err)
	}
	if _, err = local.Audio(a.ID, a.Generation, 1, 20, 25); err != nil {
		t.Fatal(err)
	}
	if local.Change(a.ID, "rating", "", 2, 0, 0) != onlineOnly {
		t.Fatal("offline server write")
	}
	check(local.Change(a.ID, "place", "", 13, 0, 0))
	check(local.Change(e.ID, "place", "", 0, 0, 1))
	local.Close()
	if UnsyncedCount(dir) != 2 {
		t.Fatal("lost edits")
	}
	c = open("reader")
	if c.cache.Load().Settings != (policy{}) {
		t.Fatal("settings lost")
	}
	if !strings.Contains(c.DownloadAlert(a.ID), "Review") {
		t.Fatal("missing place warning")
	}
	check(c.ResolveDownload(e.ID, "device", reviewFor(c, e.ID)))
	if strings.Contains(c.Downloads(""), "\"Changed\":true") {
		t.Fatal("false conflict", c.Downloads(""))
	}
	check(c.ResolveDownload(a.ID, "device", reviewFor(c, a.ID)))
	if UnsyncedCount(dir) != 0 {
		t.Fatal("sync")
	}
	c.Close()
	guest := open("guest")
	if SavedCount(dir) != 0 || guest.Download(a.ID, true) != denied {
		t.Fatal("retained after revoke")
	}
}
func TestScopedStore(t *testing.T) {
	dir := t.TempDir()
	c := testClient(t, nil)
	testShelf(c)
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s := c.cache.Load()
	if s.valid(s.Until) || s.valid(s.Last-61) {
		t.Fatal("lease")
	}
	c.lockDownloads()
	if s.valid(time.Now().Unix()) {
		t.Fatal("expired session")
	}
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	before := c.cache.Load()
	d := testClient(t, nil)
	testShelf(d)
	d.origin = "https://second.invalid"
	if err := d.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	if before.owns() || before.Scope == d.cache.Load().Scope || before.save() != locked {
		t.Fatal("stale owner")
	}
	if err := c.EraseDownloads(); err != nil || !d.cache.Load().owns() {
		t.Fatal("late purge")
	}
	if err := d.EraseDownloads(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(storeRoot(dir)); !os.IsNotExist(err) {
		t.Fatal("purge")
	}
}

func chunkFixture(t *testing.T, dir string, body []byte, fetch fixture) *Client {
	t.Helper()
	c := testClient(t, fetch)
	testShelf(c)
	b := c.shelf.find("a")
	h := newDigest(int64(len(body)))
	for i := 0; i < len(body); i += blockSize {
		addBlock(h, body[i:min(i+blockSize, len(body))])
	}
	b.Tracks = []track{{Bytes: int64(len(body)), Seconds: 60, SHA256: fmt.Sprintf("%x", h.Sum(nil))}}
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	if err := c.SetAutomatic("epub", false); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPartialDownloadResume(t *testing.T) {
	dir := t.TempDir()
	payload := bytes.Repeat([]byte("b"), blockSize+10)
	attempt := 0
	get := func(path, _, _, span, tag string) (*Reply, error) {
		if strings.HasPrefix(path, "covers/") {
			return &Reply{Code: 404}, nil
		}
		if path != "files/a/1" {
			t.Fatal("wrong scope", path)
		}
		attempt++
		if attempt == 2 {
			return nil, offline
		}
		i, j := 0, blockSize
		if attempt > 2 {
			i, j = blockSize, len(payload)
		}
		if span != fmt.Sprintf("bytes=%d-%d", i, j-1) {
			t.Fatal("repeated complete block", span)
		}
		return &Reply{206, payload[i:j], fmt.Sprintf("bytes %d-%d/%d", i, j-1, len(payload)), tag}, nil
	}
	c := chunkFixture(t, dir, payload, get)
	if c.Download("a", true) != nil {
		t.Fatal("enqueue")
	}
	pump(t, c, false, false, false)
	if SavedCount(dir) != 0 || c.NeedsReload() {
		t.Fatal("partial or blocked")
	}
	c.Close()
	resumed := chunkFixture(t, dir, payload, get)
	pump(t, resumed, false, false, false)
	if SavedCount(dir) != 1 || attempt != 3 {
		t.Fatal(resumed.Downloads("a"), attempt)
	}
	if err := resumed.Download("a", false); err != nil {
		t.Fatal(err)
	}
	if err := resumed.SetAutomatic("audio", true); err != nil {
		t.Fatal(err)
	}
	resumed.Close()
	d := chunkFixture(t, dir, payload, get)
	pump(t, d, true, true, true)
	if SavedCount(dir) != 0 || attempt != 3 {
		t.Fatal("suppression lost")
	}
}
func TestDownloadCancelWhileBlocked(t *testing.T) {
	dir := t.TempDir()
	started := make(chan struct{})
	finish := make(chan struct{})
	c := chunkFixture(t, dir, []byte("x"), func(path, _, _, span, tag string) (*Reply, error) {
		close(started)
		<-finish
		return &Reply{206, []byte("x"), "bytes 0-0/1", tag}, nil
	})
	if err := c.Download("a", true); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool)
	go func() { done <- c.RunDownloads(true, true, true) }()
	<-started
	if err := c.Download("a", false); err != nil {
		t.Fatal(err)
	}
	close(finish)
	<-done
	if SavedCount(dir) != 0 {
		t.Fatal("late response published")
	}
}
func TestCorruptOrOversizedDownload(t *testing.T) {
	for _, huge := range []bool{false, true} {
		dir := t.TempDir()
		c := chunkFixture(t, dir, []byte("x"), func(_, _, _, _, tag string) (*Reply, error) {
			if huge {
				t.Fatal("low space ignored")
			}
			return &Reply{206, []byte("z"), "bytes 0-0/1", tag}, nil
		})
		if huge {
			c.shelf.find("a").Tracks[0].Bytes = 1 << 42
		}
		if err := c.Download("a", true); err != nil {
			t.Fatal(err)
		}
		pump(t, c, false, false, false)
		if SavedCount(dir) != 0 || c.cache.Load().notice == "" {
			t.Fatal("failed verification")
		}
	}
}

func TestUncertainReconciliation(t *testing.T) {
	dir := t.TempDir()
	var body string
	var catalog string
	f := func(path, raw, _, _, tag string) (*Reply, error) {
		switch path {
		case "files/a/1":
			return &Reply{206, []byte("x"), "bytes 0-0/1", tag}, nil
		case "change":
			if body == "" {
				body = raw
				return nil, offline
			}
			if body != raw {
				t.Fatal("changed replay")
			}
			return ok(`{"revision":8,"place":{"revision":8,"seconds":13}}`)
		case "catalog":
			return ok(catalog)
		}
		return &Reply{Code: 404}, nil
	}
	c := chunkFixture(t, dir, []byte("x"), f)
	if err := c.Download("a", true); err != nil {
		t.Fatal(err)
	}
	pump(t, c, false, false, false)
	local, err := OpenSaved(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = local.Change("a", "place", "", 13, 0, 0); err != nil {
		t.Fatal(err)
	}
	local.Close()
	c = chunkFixture(t, dir, []byte("x"), f)
	if c.ResolveDownload("a", "device", reviewFor(c, "a")) == nil || body == "" || !strings.Contains(body, `"mapId":""`) {
		t.Fatal("lost uncertain save")
	}
	c.Close()
	c = chunkFixture(t, dir, []byte("x"), f)
	if c.ResolveDownload("a", "device", reviewFor(c, "a")) != conflict {
		t.Fatal("unsafe retry")
	}
	b := *c.shelf.find("a")
	b.Pair = ""
	b.Place = place{Revision: 8, Seconds: 13}
	catalog = "{" + account + `,"snapshot":"current","download":true,"items":[` + encode(b) + "]}"
	if err = c.ResolveDownload("a", "retry", reviewFor(c, "a")); err != nil || UnsyncedCount(dir) != 0 {
		t.Fatal("replay", err)
	}
}

func reviewFor(c *Client, id string) string {
	var view downloadView
	_ = json.Unmarshal([]byte(c.Downloads("")), &view)
	for _, v := range view.Pending {
		if v.ID == id {
			return v.Review
		}
	}
	return ""
}
