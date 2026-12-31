package mobile

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func artClient(t *testing.T, dir string) *Client {
	t.Helper()
	c := testClient(t, nil)
	testShelf(c)
	c.shelf.Items[0].Contributors = []person{{ID: "author"}}
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPictureReopenRefreshAndRevocation(t *testing.T) {
	dir := t.TempDir()
	c := artClient(t, dir)
	cover := c.Picture("a", false)
	portrait := c.Picture("author", true)
	if cover == nil || portrait == nil || c.Picture("absent", false) != nil || c.Picture("a", true) != nil {
		t.Fatal("membership")
	}
	cover.Store([]byte("cover"))
	portrait.Store([]byte("portrait"))
	if !hexDigest.MatchString(cover.name) || SavedCount(dir) != 0 || !MaySkipRemovalPrompt(dir) {
		t.Fatal("artwork changed download state")
	}
	c.Disconnect()
	cover.Store([]byte("late"))
	c = artClient(t, dir)
	p := c.Picture("a", false)
	if cover.Read() != nil || string(p.Read()) != "cover" || !p.Fresh() || string(c.Picture("author", true).Read()) != "portrait" {
		t.Fatal("reopen")
	}
	if err := c.refreshDownloads(&c.shelf); err != nil || string(p.Read()) != "cover" {
		t.Fatal("ordinary update discarded art")
	}
	c.RefreshPictures()
	p.Store([]byte("late"))
	fresh := c.Picture("a", false)
	if string(fresh.Read()) != "cover" || fresh.Fresh() || p.Read() != nil {
		t.Fatal("refresh did not fence old work")
	}
	fresh.Store([]byte("replacement"))
	if string(fresh.Read()) != "replacement" {
		t.Fatal("refresh")
	}
	c.shelf.Items[1].Generation = "new"
	if c.Picture("a", false).Read() != nil || fresh.Read() != nil {
		t.Fatal("stale paired art")
	}
	c.shelf.Items[1].Generation = "genE"
	c.shelf.Download = false
	if err := c.refreshDownloads(&c.shelf); err != nil {
		t.Fatal(err)
	}
	fresh.Store([]byte("late"))
	if _, err := os.Stat(fresh.path()); !os.IsNotExist(err) || c.Picture("a", false) != nil {
		t.Fatal("revocation")
	}
}

func TestPictureAccessAndPurge(t *testing.T) {
	dir := t.TempDir()
	c := artClient(t, dir)
	p := c.Picture("e", false)
	p.Store([]byte("safe"))
	c.cache.Load().Until = time.Now().Unix()
	p.Store([]byte("late"))
	if p.Read() != nil || c.Picture("e", false) != nil {
		t.Fatal("expired lease")
	}
	d := artClient(t, dir)
	if string(d.Picture("e", false).Read()) != "safe" {
		t.Fatal("lease renewal")
	}
	d.origin = "https://other.invalid"
	if err := d.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	p.Store([]byte("late"))
	if p.Read() != nil || d.Picture("e", false).Read() != nil {
		t.Fatal("switched server")
	}
	second := d.Picture("e", false)
	second.Store([]byte("signed in"))
	if d.EraseDownloads() != nil {
		t.Fatal("sign out")
	}
	second.Store([]byte("late"))
	if _, err := os.Stat(second.path()); !os.IsNotExist(err) {
		t.Fatal("late write after sign-out")
	}
}

func TestPictureOfflineSingleEdition(t *testing.T) {
	dir := t.TempDir()
	body := []byte("test audio")
	outage := false
	c := chunkFixture(t, dir, body, func(path, _, _, _, tag string) (*Reply, error) {
		switch path {
		case "files/a/1":
			return &Reply{206, body, "bytes 0-9/10", tag}, nil
		case "covers/a":
			if outage {
				return &Reply{Code: 503}, nil
			}
			return ok("pinned")
		}
		t.Fatal("unexpected network", path)
		return nil, offline
	})
	c.shelf.Items[0].Contributors = []person{{ID: "author"}}
	refreshed(t, c)
	c.Picture("author", true).Store([]byte("portrait"))
	c.Picture("a", false).Store([]byte("cached"))
	if err := c.Download("a", true); err != nil {
		t.Fatal(err)
	}
	pump(t, c, false, false, false)
	outage = true
	online := c.Picture("a", false)
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(online.path(), old, old); err != nil {
		t.Fatal(err)
	}
	result := c.FetchPicture("a", false, online)
	if result == nil || !result.Temporary || string(result.Data) != "pinned" || string(online.Read()) != "cached" || online.Fresh() {
		t.Fatal("pinned fallback must not replace newer artwork")
	}
	c.Disconnect()
	local, err := OpenSaved(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	p := local.Picture("a", false)
	if local.shelf.find("a").Pair != "e" || local.shelf.find("e").Stored || local.shelf.find("a").MapID != "" || local.Picture("e", false) != nil || string(p.Read()) != "cached" || string(local.Picture("author", true).Read()) != "portrait" {
		t.Fatal("offline single edition")
	}
	p.Store([]byte("late"))
	if local.FetchPicture("a", false, p) != nil || string(p.Read()) != "cached" {
		t.Fatal("offline data changed")
	}
	if err := os.RemoveAll(p.owner.artDir()); err != nil {
		t.Fatal(err)
	}
	if data, err := local.Cover("a"); err != nil || string(data) != "pinned" {
		t.Fatal("lost downloaded cover", err)
	}
}

func TestPictureTransientFailureAndRemoval(t *testing.T) {
	for _, status := range []int{503, 404, 403, 410} {
		c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
			if path != "covers/e" {
				t.Fatal("unexpected request", path)
			}
			return &Reply{Code: status}, nil
		})
		testShelf(c)
		if err := c.EnableDownloads(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		p := c.Picture("e", false)
		p.Store([]byte("preview"))
		for _, handle := range []*CachedPicture{p, nil} {
			result := c.FetchPicture("e", false, handle)
			if status == 503 && (result == nil || !result.Temporary || result.Data != nil) ||
				status != 503 && result != nil {
				t.Fatal("wrong artwork response", status, result)
			}
		}
		if (string(p.Read()) == "preview") != (status == 503) {
			t.Fatal("preview handling", status)
		}
	}
}

func TestPictureLimits(t *testing.T) {
	c := artClient(t, t.TempDir())
	p := c.Picture("a", false)
	p.Store(bytes.Repeat([]byte{1}, artMax+1))
	if p.Read() != nil {
		t.Fatal("oversize")
	}
	p.Store([]byte("old"))
	old := time.Now().Add(-25 * time.Hour)
	if os.Chtimes(p.path(), old, old) != nil || string(p.Read()) != "old" || p.Fresh() {
		t.Fatal("age")
	}
	d := p.owner.artDir()
	for i := 0; i < artCount-1; i++ {
		if err := os.WriteFile(filepath.Join(d, hashName(fmt.Sprint(i))), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p.owner.art = nil
	q := c.Picture("e", false)
	q.Store([]byte("new"))
	if p.Read() != nil || string(q.Read()) != "new" || len(q.owner.art.entries) != artCount {
		t.Fatal("count limit")
	}
	q.owner.art.bytes = artBudget
	p.Store([]byte("other"))
	if q.owner.art.bytes > artBudget || string(p.Read()) != "other" {
		t.Fatal("byte limit")
	}
	disk.Lock()
	room := p.owner.roomForBook(1 << 60)
	disk.Unlock()
	if room || p.Read() != nil || c.StoragePaused() {
		t.Fatal("low space")
	}
}
