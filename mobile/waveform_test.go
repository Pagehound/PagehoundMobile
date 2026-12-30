package mobile

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The same values run through the native binding in SharedWaveformTest.kt and
// WaveformTests.swift, and in the other Pagehound apps.
func waveLevels() []byte {
	levels := make([]byte, 1000)
	for i := range levels {
		levels[i] = byte(i*i%151 + 20 + i/125%2*40)
	}
	return levels
}

func TestSharedWaveformReduction(t *testing.T) {
	levels := waveLevels()
	if fmt.Sprintf("%x", sha256.Sum256(levels)) != "08ca9ab1ddf88b3880b58071e29b89f3248c4168301ddc58fbaa3d10f9a3da23" {
		t.Fatal("input")
	}
	near := func(got []float64, want ...float64) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatal(got)
		}
		for i := range want {
			if math.Abs(got[i]-want[i]) > .00005001 {
				t.Fatal(i, got[i], want[i])
			}
		}
	}
	near(bars(levels, 8), .2532, .9173, .2461, .8979, .2354, 1, .2, .9315)
	all := bars(levels, 96)
	near(all[:6], .2, .572, .6057, .3474, .4125, .4928)
	near(all[93:], .9402, .6473, .9568)
	sum := 0.0
	for _, v := range all {
		sum += v
	}
	near([]float64{sum}, 61.1498)
	near(bars([]byte{150, 152, 151, 150}, 4), .9373, 1, .9686, .9373)
	near(bars(make([]byte, 9), 4), 0, 0, 0, 0)
	near(bars([]byte{90, 90, 180, 180}, 4), .2, .2, 1, 1)
	near(bars([]byte{90, 180}, 4), .2, .2, 1, 1)
	near(bars(nil, 4))
	near(bars(levels, 0))
	if WaveformBars(make([]byte, 4), 2) != "[0,0]" {
		t.Fatal(WaveformBars(make([]byte, 4), 2))
	}
}

func waveReply(generation string) (*Reply, error) {
	return ok(encode(waveform{1, generation, 70, 500, -60, 1000, waveLevels()}))
}

func waveClient(t *testing.T, dir string, f fixture) *Client {
	t.Helper()
	c := testClient(t, f)
	testShelf(c)
	c.shelf.find("a").Waveform = "/v1/waveforms/a"
	if dir != "" {
		if err := c.EnableDownloads(dir); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func shaped(shape string) bool {
	var heights []float64
	return json.Unmarshal([]byte(shape), &heights) == nil && len(heights) == 96 && math.Abs(heights[1]-.572) < .0001
}

// Record a finished download without transferring its tracks.
func keep(t *testing.T, c *Client, ids ...string) {
	t.Helper()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	for _, id := range ids {
		b := *c.shelf.find(id)
		if err := os.MkdirAll(s.path(id), 0700); err != nil {
			t.Fatal(err)
		}
		for i, tr := range b.Tracks {
			if err := os.WriteFile(trackPath(s.path(id), i), make([]byte, tr.Bytes), 0600); err != nil {
				t.Fatal(err)
			}
		}
		s.Books[id] = snapshot(b, nil, 15)
	}
	s.Settings = policy{}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
}

func TestWaveformRejectsUnusableAnswers(t *testing.T) {
	valid := waveform{1, "genA", 70, 500, -60, 1000, waveLevels()}
	change := func(edit func(*waveform)) string { w := valid; edit(&w); return encode(w) }
	for name, reply := range map[string]*Reply{
		"version":    {Code: 200, Data: []byte(change(func(w *waveform) { w.Version = 2 }))},
		"generation": {Code: 200, Data: []byte(change(func(w *waveform) { w.Generation = "genB" }))},
		"empty":      {Code: 200, Data: []byte(change(func(w *waveform) { w.Count, w.Levels = 0, nil }))},
		"count":      {Code: 200, Data: []byte(change(func(w *waveform) { w.Count-- }))},
		"base64":     {Code: 200, Data: []byte(`{"version":1,"generation":"genA","count":3,"levels":"!!!!"}`)},
		"oversized":  {Code: 200, Data: make([]byte, waveLimit+1)},
		"missing":    {Code: 404},
		"denied":     {Code: 403},
		"conflict":   {Code: 409},
		"failing":    {Code: 500},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			dir := t.TempDir()
			c := waveClient(t, dir, func(path, _, _, _, _ string) (*Reply, error) {
				if path != "waveforms/a" {
					t.Fatal(path)
				}
				calls++
				return reply, nil
			})
			for range 3 {
				if c.Waveform("a", "genA") != "" {
					t.Fatal("accepted")
				}
			}
			if calls != 1 || c.AccessChanged() || c.NeedsReload() || c.Closed() || c.DownloadAlert("a") != "" {
				t.Fatal("disturbed the library", calls)
			}
			if files, _ := os.ReadDir(c.cache.Load().waveDir()); len(files) != 0 {
				t.Fatal("stored")
			}
			// A temporary failure is retried soon, a permanent one is not.
			temporary := name == "failing" || name == "conflict"
			if until := c.waves.misses[missKey("a", "genA")]; (until != always) != temporary {
				t.Fatal(until)
			}
			c.waves.retry()
			c.Waveform("a", "genA")
			if calls != 2 {
				t.Fatal("not asked again after a complete refresh")
			}
		})
	}
}

func TestWaveformNeedsAnnouncedPath(t *testing.T) {
	c := waveClient(t, t.TempDir(), func(path, _, _, _, _ string) (*Reply, error) {
		t.Fatal(path)
		return nil, invalid
	})
	var old, pending edition
	if json.Unmarshal([]byte(`{}`), &old) != nil || json.Unmarshal([]byte(`{"waveform":null}`), &pending) != nil || old.Waveform+pending.Waveform != "" {
		t.Fatal("older server")
	}
	for _, path := range []string{"", "/v1/waveforms/other", "https://elsewhere.invalid/v1/waveforms/a", "/v1/waveforms/a?x"} {
		c.shelf.find("a").Waveform = path
		if c.Waveform("a", "genA") != "" {
			t.Fatal(path)
		}
	}
	c.shelf.find("a").Waveform = "/v1/waveforms/a"
	c.shelf.find("e").Waveform = "/v1/waveforms/e"
	if c.Waveform("a", "genB")+c.Waveform("e", "genE")+c.Waveform("absent", "genA") != "" {
		t.Fatal("wrong recording")
	}
}

func TestWaveformCachedByGeneration(t *testing.T) {
	dir := t.TempDir()
	generation := "genA"
	calls := 0
	serve := func(path, _, _, _, _ string) (*Reply, error) { calls++; return waveReply(generation) }
	c := waveClient(t, dir, serve)
	if !shaped(c.Waveform("a", "genA")) || !shaped(c.Waveform("a", "genA")) || calls != 1 {
		t.Fatal(calls)
	}
	s := c.cache.Load()
	data, err := os.ReadFile(s.wavePath("genA"))
	var saved waveform
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.BucketMs != 500 || saved.FloorDb != -60 || saved.Seconds != 70 || strings.Contains(string(data), `"a"`) {
		t.Fatal(string(data[:80]), err)
	}
	c.Disconnect()
	c = waveClient(t, dir, serve)
	// Another library's copy of the same files has the same picture.
	twin := *c.shelf.find("a")
	twin.ID, twin.Pair, twin.Waveform = "twin", "", ""
	c.shelf.byID["twin"] = len(c.shelf.Items)
	c.shelf.Items = append(c.shelf.Items, twin)
	if !shaped(c.Waveform("a", "genA")) || !shaped(c.Waveform("twin", "genA")) || calls != 1 {
		t.Fatal("did not reuse the file", calls)
	}
	if err := os.WriteFile(c.cache.Load().wavePath("genA"), data[:len(data)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if !shaped(c.Waveform("a", "genA")) || calls != 2 || c.cache.Load() == nil {
		t.Fatal("damaged file", calls)
	}
	// Replacing the recording drops the old file even on a legacy server.
	generation = "genB"
	c.shelf.find("a").Generation = "genB"
	c.shelf.find("twin").Generation = "genB"
	if err := os.WriteFile(filepath.Join(c.cache.Load().waveDir(), "new"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.refreshDownloads(&c.shelf); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(c.cache.Load().waveDir()); len(files) != 0 {
		t.Fatal("kept", files)
	}
	if c.Waveform("a", "genA") != "" || !shaped(c.Waveform("a", "genB")) || calls != 3 {
		t.Fatal("replacement", calls)
	}
	if err := c.EraseDownloads(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.waveDir()); !os.IsNotExist(err) {
		t.Fatal("sign-out")
	}
}

func TestWaveformWithoutDownloadPermission(t *testing.T) {
	calls := 0
	c := waveClient(t, "", func(string, string, string, string, string) (*Reply, error) {
		if calls++; calls > 1 {
			return nil, offline
		}
		return waveReply("genA")
	})
	c.shelf.Download = false
	dir := t.TempDir()
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if !shaped(c.Waveform("a", "genA")) || calls != 1 {
			t.Fatal(calls)
		}
	}
	// A second view's late failure cannot erase the picture.
	c.waves.miss("a", "genA", always, c.waves.round)
	c.waves.retry()
	if !shaped(c.Waveform("a", "genA")) {
		t.Fatal("lost")
	}
	if _, err := os.Stat(storeRoot(dir)); !os.IsNotExist(err) {
		t.Fatal("wrote to disk")
	}
}

func TestLateWaveformAfterChange(t *testing.T) {
	for _, change := range []string{"same recording", "replaced", "removed", "revoked", "erased", "signed out"} {
		t.Run(change, func(t *testing.T) {
			started, finish := make(chan bool), make(chan bool)
			c := waveClient(t, t.TempDir(), func(string, string, string, string, string) (*Reply, error) {
				started <- true
				<-finish
				return waveReply("genA")
			})
			s := c.cache.Load()
			result := make(chan string)
			go func() { result <- c.Waveform("a", "genA") }()
			<-started
			switch change {
			case "same recording", "replaced", "removed":
				c.mu.Lock()
				next := library{Download: true, byID: map[string]int{}}
				if change != "removed" {
					b := *c.shelf.find("a")
					b.Timeline++
					if change == "replaced" {
						b.Generation = "genB"
					}
					next.Items, next.byID["a"] = []edition{b}, 0
				}
				if err := c.refreshDownloads(&next); err != nil {
					t.Error(err)
				}
				c.shelf = next
				c.mu.Unlock()
			case "revoked":
				c.revokeAccess()
			case "erased":
				if err := c.EraseDownloads(); err != nil {
					t.Error(err)
				}
			case "signed out":
				go c.Close()
				for !c.Closed() {
					time.Sleep(time.Millisecond)
				}
			}
			close(finish)
			shape := <-result
			_, err := os.Stat(s.wavePath("genA"))
			if want := change == "same recording"; shaped(shape) != want || (err == nil) != want {
				t.Fatal(shape, err)
			}
		})
	}
}

func TestConcurrentWaveformViews(t *testing.T) {
	c := waveClient(t, t.TempDir(), func(string, string, string, string, string) (*Reply, error) { return waveReply("genA") })
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			if !shaped(c.Waveform("a", "genA")) {
				t.Error("missing")
			}
		})
	}
	wait.Wait()
}

func TestWaveformArrivesByDelta(t *testing.T) {
	var next []edition
	requests := []string{}
	c, sessions := accessShelf(t, func(path, _, _, _, _ string) (*Reply, error) {
		requests = append(requests, path)
		switch path {
		case "catalog?since=base":
			return accessPage(next, "")
		case "waveforms/a":
			return waveReply("genA")
		}
		t.Fatal(path)
		return nil, invalid
	})
	pending := stagePairedPlace(t, c, sessions.dir, false)
	c.cache.Load().Settings = policy{}
	a := c.shelf.find("a")
	a.Timeline, a.Place.Seconds = 23, 7
	next = slices.Clone(c.shelf.Items)
	next[0].Waveform, next[0].Place.Seconds, next[0].Place.Revision = "/v1/waveforms/a", 55, 9
	c.waves.miss("a", "genA", always, 0)
	if c.Waveform("a", "genA") != "" {
		t.Fatal("early")
	}
	c.CheckLibraryAccessFor("", "a")
	if a = c.shelf.find("a"); a.Timeline != 23 || a.Place.Seconds != 7 || a.Place.Revision != 0 || c.AccessChanged() ||
		encode(c.cache.Load().Pending["a"]) != encode(pending) {
		t.Fatal("moved the player")
	}
	// The worker fills in the downloaded book, with no complete refresh.
	pump(t, c, false, true, true)
	pump(t, c, true, true, false)
	if len(requests) != 1 {
		t.Fatal("ignored Wi-Fi or playback", requests)
	}
	pump(t, c, true, false, true)
	pump(t, c, true, false, true)
	if len(requests) != 2 {
		t.Fatal(requests)
	}
	c.Disconnect()
	saved, err := OpenDownloads(sessions.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()
	if !shaped(saved.Waveform("a", "genA")) {
		t.Fatal("offline")
	}
	s := saved.cache.Load()
	s.Last, s.Until = 0, 1
	if saved.Waveform("a", "genA") != "" {
		t.Fatal("expired lease")
	}
}

// Every launch walks the full catalog, so a waveform measured before this
// version was installed is never missed. Nothing saved needs discarding.
func TestOpeningNeverResumesASnapshot(t *testing.T) {
	var paths []string
	c, _ := accessShelf(t, func(path, _, _, _, _ string) (*Reply, error) {
		paths = append(paths, path)
		return accessPage(nil, "")
	})
	c.shelf.checked = "later"
	if _, err := c.OpenLibrary(); err != nil || !slices.Equal(paths, []string{"catalog"}) {
		t.Fatal(paths, err)
	}
}

func TestOfflineWaveformNeedsDownload(t *testing.T) {
	dir := t.TempDir()
	c := waveClient(t, dir, func(string, string, string, string, string) (*Reply, error) { return waveReply("genA") })
	if !shaped(c.Waveform("a", "genA")) {
		t.Fatal("online")
	}
	c.shelf.find("e").Tracks = []track{{Bytes: 1}}
	keep(t, c, "e")
	c.Disconnect()
	saved, err := OpenDownloads(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()
	// Even if a caller could name the recording, only saved books open here.
	b := edition{ID: "a", Generation: "genA", Kind: "audio", Waveform: "/v1/waveforms/a"}
	saved.shelf.byID["a"] = len(saved.shelf.Items)
	saved.shelf.Items = append(saved.shelf.Items, b)
	if saved.Waveform("a", "genA") != "" {
		t.Fatal("opened a recording that was not downloaded")
	}
}

func TestDownloadKeepsWaveform(t *testing.T) {
	dir := t.TempDir()
	waves := 0
	c := chunkFixture(t, dir, []byte("x"), func(path, _, _, _, tag string) (*Reply, error) {
		switch path {
		case "waveforms/a":
			waves++
			return waveReply("genA")
		case "files/a/1":
			return &Reply{206, []byte("x"), "bytes 0-0/1", tag}, nil
		}
		return &Reply{Code: 404}, nil
	})
	c.shelf.find("a").Waveform = "/v1/waveforms/a"
	s := c.cache.Load()
	// Seen earlier, then removed to make room for other recordings.
	if !shaped(c.Waveform("a", "genA")) || os.Remove(s.wavePath("genA")) != nil {
		t.Fatal("setup")
	}
	if err := c.Download("a", true); err != nil {
		t.Fatal(err)
	}
	pump(t, c, false, false, false)
	if _, err := os.Stat(s.wavePath("genA")); err != nil || waves != 2 || SavedCount(dir) != 1 {
		t.Fatal(err, waves)
	}
	c.Disconnect()
	saved, err := OpenDownloads(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()
	if !shaped(saved.Waveform("a", "genA")) {
		t.Fatal("offline")
	}
}

func TestWaveformBackfillIsBounded(t *testing.T) {
	requests := map[string]int{}
	broken := true
	c := waveClient(t, t.TempDir(), func(path, _, _, _, _ string) (*Reply, error) {
		requests[path]++
		if path == "waveforms/a" && broken {
			return &Reply{Code: 404}, nil
		}
		return waveReply(map[string]string{"waveforms/a": "genA", "waveforms/b": "genB"}[path])
	})
	b := *c.shelf.find("a")
	b.ID, b.Generation, b.Pair, b.Waveform = "b", "genB", "", "/v1/waveforms/b"
	c.shelf.byID["b"] = len(c.shelf.Items)
	c.shelf.Items = append(c.shelf.Items, b)
	keep(t, c, "a", "b")
	s := c.cache.Load()
	for range 6 {
		pump(t, c, true, true, true)
	}
	if requests["waveforms/a"] != 1 || requests["waveforms/b"] != 1 || s.notice != "" || !s.retry.IsZero() || len(s.Skip) != 0 {
		t.Fatal("one failure held up the next book or repeated", requests)
	}
	// A valid answer that cannot be saved is still drawn, never refetched
	// in a loop, and saved once there is room.
	broken = false
	c.waves.retry()
	if os.RemoveAll(s.waveDir()) != nil || os.WriteFile(s.waveDir(), nil, 0600) != nil {
		t.Fatal("setup")
	}
	for range 6 {
		pump(t, c, true, true, true)
	}
	if requests["waveforms/a"] != 2 || requests["waveforms/b"] != 2 || !shaped(c.Waveform("a", "genA")) || requests["waveforms/a"] != 2 {
		t.Fatal("full storage", requests)
	}
	os.Remove(s.waveDir())
	for generation, e := range c.waves.shapes {
		if e.until > time.Now().Unix()+300 {
			t.Fatal("kept too long")
		}
		c.waves.shapes[generation] = waveShape{e.heights, 0}
	}
	for range 3 {
		pump(t, c, true, true, true)
	}
	if files, _ := os.ReadDir(s.waveDir()); len(files) != 2 || len(c.waves.shapes) != 0 {
		t.Fatal("did not recover", files)
	}
}

func TestWaveformCacheLimit(t *testing.T) {
	c := waveClient(t, t.TempDir(), nil)
	s := c.cache.Load()
	save := func(name string) {
		t.Helper()
		disk.Lock()
		defer disk.Unlock()
		if !s.saveWaveform(&waveform{1, name, 1, 500, -60, 1, []byte{9}}) {
			t.Fatal(name)
		}
	}
	old := time.Now().Add(-time.Hour)
	for i := range 80 {
		name := fmt.Sprint("saved-", i)
		s.Books[name] = savedBook{Book: edition{ID: name, Generation: name}}
		save(name)
		os.Chtimes(s.wavePath(name), old, old)
	}
	for i := range waveCount + 1 {
		name := fmt.Sprint("loose-", i)
		save(name)
		when := old.Add(time.Duration(i) * time.Second)
		os.Chtimes(s.wavePath(name), when, when)
	}
	files, _ := os.ReadDir(s.waveDir())
	_, first := os.Stat(s.wavePath("loose-0"))
	_, last := os.Stat(s.wavePath("loose-64"))
	_, pinned := os.Stat(s.wavePath("saved-0"))
	if len(files) != 80+waveCount || first == nil || last != nil || pinned != nil {
		t.Fatal(len(files), first, last, pinned)
	}
	// Removed downloads count towards the limit again, at once and after a
	// refresh. Files that aren't ours stay.
	keep(t, c, "a")
	save("genA")
	os.Chtimes(s.wavePath("genA"), old.Add(-time.Hour), old.Add(-time.Hour))
	if err := c.Download("a", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.wavePath("genA")); err == nil {
		t.Fatal("kept a removed download over the limit")
	}
	if err := os.WriteFile(filepath.Join(s.waveDir(), "notes"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	next := library{Download: true, byID: map[string]int{}}
	for i := range 80 {
		name := fmt.Sprint("saved-", i)
		next.byID[name] = i
		next.Items = append(next.Items, edition{ID: name, Kind: "audio", Generation: name, Tracks: []track{{Bytes: 1}}})
	}
	if err := c.refreshDownloads(&next); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(s.waveDir()); len(files) != waveCount+1 {
		t.Fatal("refresh kept too many", len(files))
	}
}

func TestLateFailureDoesNotHideNewWaveform(t *testing.T) {
	for _, change := range []string{"refresh", "announced", "announced copy", "none"} {
		t.Run(change, func(t *testing.T) {
			started, finish := make(chan bool), make(chan bool)
			calls := 0
			c := waveClient(t, t.TempDir(), func(string, string, string, string, string) (*Reply, error) {
				if calls++; calls > 1 {
					return waveReply("genA")
				}
				started <- true
				<-finish
				return &Reply{Code: 404}, nil
			})
			twin := *c.shelf.find("a")
			twin.ID, twin.Pair, twin.Waveform = "twin", "", "/v1/waveforms/twin"
			c.shelf.byID["twin"] = len(c.shelf.Items)
			c.shelf.Items = append(c.shelf.Items, twin)
			result := make(chan string)
			go func() { result <- c.Waveform("a", "genA") }()
			<-started
			switch change {
			case "refresh":
				c.waves.retry()
			case "announced":
				c.waves.announced("a", "genA")
			}
			close(finish)
			if <-result != "" {
				t.Fatal("shape from a failure")
			}
			id := "a"
			if change == "announced copy" {
				// The same recording in another library has its own access.
				id = "twin"
			}
			if want := change != "none"; shaped(c.Waveform(id, "genA")) != want {
				t.Fatal(calls)
			}
		})
	}
}

func TestDownloadSavesWaveformAfterFullStorage(t *testing.T) {
	c := chunkFixture(t, t.TempDir(), []byte("x"), func(path, _, _, _, tag string) (*Reply, error) {
		switch path {
		case "waveforms/a":
			return waveReply("genA")
		case "files/a/1":
			return &Reply{206, []byte("x"), "bytes 0-0/1", tag}, nil
		}
		return &Reply{Code: 404}, nil
	})
	c.shelf.find("a").Waveform = "/v1/waveforms/a"
	s := c.cache.Load()
	if os.WriteFile(s.waveDir(), nil, 0600) != nil || !shaped(c.Waveform("a", "genA")) || os.Remove(s.waveDir()) != nil {
		t.Fatal("setup")
	}
	if err := c.Download("a", true); err != nil {
		t.Fatal(err)
	}
	pump(t, c, false, false, false)
	if _, err := os.Stat(s.wavePath("genA")); err != nil {
		t.Fatal(err)
	}
}
