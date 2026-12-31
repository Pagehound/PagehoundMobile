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
			if files := waveNames(c.waveDir); len(files) != 0 {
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
	data, err := os.ReadFile(c.waveFile("genA"))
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
	if err := os.WriteFile(c.waveFile("genA"), data[:len(data)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if !shaped(c.Waveform("a", "genA")) || calls != 2 || c.cache.Load() == nil {
		t.Fatal("damaged file", calls)
	}
	// Replacing the recording drops the old file even on a legacy server.
	generation = "genB"
	c.shelf.find("a").Generation = "genB"
	c.shelf.find("twin").Generation = "genB"
	if err := os.WriteFile(filepath.Join(c.waveDir, "new"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	refreshed(t, c)
	if files := waveNames(c.waveDir); len(files) != 0 {
		t.Fatal("kept", files)
	}
	if c.Waveform("a", "genA") != "" || !shaped(c.Waveform("a", "genB")) || calls != 3 {
		t.Fatal("replacement", calls)
	}
	if err := c.EraseDownloads(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(c.waveDir); !os.IsNotExist(err) {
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
	if _, err := os.Stat(storeRoot(dir)); !os.IsNotExist(err) || c.HasDownloads() || c.Downloads("") != "" || c.DownloadAlert("a") != "" {
		t.Fatal("created download state")
	}
	// The next launch draws it even if the server can't send it again.
	c.Disconnect()
	c = waveClient(t, "", func(string, string, string, string, string) (*Reply, error) { return nil, offline })
	c.shelf.Download = false
	if err := c.EnableDownloads(dir); err != nil || !shaped(c.Waveform("a", "genA")) {
		t.Fatal("restart", err)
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
			result := make(chan string)
			go func() { result <- c.Waveform("a", "genA") }()
			<-started
			switch change {
			case "same recording", "replaced", "removed":
				next := library{Download: true, byID: map[string]int{}}
				if change != "removed" {
					b := *c.shelf.find("a")
					b.Timeline++
					if change == "replaced" {
						b.Generation = "genB"
					}
					next.Items, next.byID["a"] = []edition{b}, 0
				}
				refreshed(t, c, &next)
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
			_, err := os.Stat(c.waveFile("genA"))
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
		if strings.HasPrefix(path, "covers/") {
			return &Reply{Code: 404}, nil
		}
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
	saved, err := OpenSaved(sessions.dir)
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

// The drawing needs a listed book and a valid lease, not a download.
func TestOfflineWaveformOfListedBook(t *testing.T) {
	for _, downloads := range []bool{true, false} {
		dir := t.TempDir()
		c := waveClient(t, "", serveWave)
		c.shelf.Download = downloads
		if err := c.EnableDownloads(dir); err != nil || !shaped(c.Waveform("a", "genA")) {
			t.Fatal("online", err)
		}
		c.Disconnect()
		saved, err := OpenSaved(dir)
		if err != nil {
			t.Fatal(err)
		}
		if saved.shelf.find("a").Stored || !shaped(saved.Waveform("a", "genA")) || saved.Waveform("a", "genB") != "" {
			t.Fatal("a book that was only shown online lost its waveform")
		}
		delete(saved.shelf.byID, "a")
		if saved.Waveform("a", "genA") != "" {
			t.Fatal("opened a recording that is not listed")
		}
		saved.shelf.byID["a"] = 0
		saved.leaseUntil.Store(1)
		if saved.Waveform("a", "genA") != "" || !saved.AccessEnded() {
			t.Fatal("opened after the lease")
		}
		saved.Disconnect()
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
	// Seen earlier, then removed to make room for other recordings.
	if !shaped(c.Waveform("a", "genA")) || os.Remove(c.waveFile("genA")) != nil {
		t.Fatal("setup")
	}
	if err := c.Download("a", true); err != nil {
		t.Fatal(err)
	}
	pump(t, c, false, false, false)
	if _, err := os.Stat(c.waveFile("genA")); err != nil || waves != 2 || SavedCount(dir) != 1 {
		t.Fatal(err, waves)
	}
	c.Disconnect()
	saved, err := OpenSaved(dir)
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
	if os.RemoveAll(c.waveDir) != nil || os.WriteFile(c.waveDir, nil, 0600) != nil {
		t.Fatal("setup")
	}
	for range 6 {
		pump(t, c, true, true, true)
	}
	if requests["waveforms/a"] != 2 || requests["waveforms/b"] != 2 || !shaped(c.Waveform("a", "genA")) || requests["waveforms/a"] != 2 {
		t.Fatal("full storage", requests)
	}
	os.Remove(c.waveDir)
	for generation, e := range c.waves.shapes {
		if e.until > time.Now().Unix()+300 {
			t.Fatal("kept too long")
		}
		c.waves.shapes[generation] = waveShape{e.heights, 0}
	}
	for range 3 {
		pump(t, c, true, true, true)
	}
	if files := waveNames(c.waveDir); len(files) != 2 || len(c.waves.shapes) != 0 {
		t.Fatal("did not recover", files)
	}
}

// Small files and a small budget stand in for 200 MB.
func waveBudgetOf(t *testing.T, files int64) {
	t.Helper()
	full := waveBudget
	size := int64(len(encode(waveform{1, "loose-00", 1, 500, -60, 1, []byte{9}})))
	waveBudget = files*size + size/2
	t.Cleanup(func() { waveBudget = full })
}

func TestWaveformCacheLimit(t *testing.T) {
	if waveBudget != 200<<20 {
		t.Fatal(waveBudget)
	}
	waveBudgetOf(t, 64)
	c := waveClient(t, t.TempDir(), nil)
	s := c.cache.Load()
	save := func(name string, when time.Time) {
		t.Helper()
		disk.Lock()
		defer disk.Unlock()
		if !c.saveWave(&waveform{1, name, 1, 500, -60, 1, []byte{9}}) {
			t.Fatal(name)
		}
		os.Chtimes(c.waveFile(name), when, when)
	}
	there := func(name string) bool { _, err := os.Stat(c.waveFile(name)); return err == nil }
	old := time.Now().Add(-9 * time.Hour)
	// Downloaded ones don't count, even when they alone are over the limit.
	for i := range 80 {
		name := fmt.Sprintf("saved-%02d", i)
		s.Books[name] = savedBook{Book: edition{ID: name, Generation: name}}
		save(name, old)
	}
	for i := range 64 {
		save(fmt.Sprintf("loose-%02d", i), old.Add(time.Duration(i)*time.Second))
	}
	// Opening one makes it the newest.
	c.shelf.find("a").Generation = "loose-00"
	if c.Waveform("a", "loose-00") == "" {
		t.Fatal("read")
	}
	save("loose-64", time.Now())
	files := waveNames(c.waveDir)
	if len(files) != 80+64 || !there("loose-00") || there("loose-01") || !there("loose-64") || !there("saved-00") {
		t.Fatal(len(files), there("loose-00"), there("loose-01"))
	}
	// A removed download counts again, at once and after a refresh. Files
	// that aren't ours stay.
	c.shelf.find("a").Generation = "genA"
	keep(t, c, "a")
	save("genA", old.Add(-time.Hour))
	if err := c.Download("a", false); err != nil {
		t.Fatal(err)
	}
	if there("genA") {
		t.Fatal("kept a removed download over the limit")
	}
	if err := os.WriteFile(filepath.Join(c.waveDir, "notes"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	next := library{Download: true, byID: map[string]int{}}
	for i := range 80 {
		name := fmt.Sprintf("saved-%02d", i)
		next.byID[name] = i
		next.Items = append(next.Items, edition{ID: name, Kind: "audio", Generation: name, Tracks: []track{{Bytes: 1}}})
	}
	refreshed(t, c, &next)
	if files := waveNames(c.waveDir); len(files) != 64 {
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
	if os.RemoveAll(c.waveDir) != nil || os.WriteFile(c.waveDir, nil, 0600) != nil || !shaped(c.Waveform("a", "genA")) || os.Remove(c.waveDir) != nil {
		t.Fatal("setup")
	}
	if err := c.Download("a", true); err != nil {
		t.Fatal(err)
	}
	pump(t, c, false, false, false)
	if _, err := os.Stat(c.waveFile("genA")); err != nil {
		t.Fatal(err)
	}
}

func streaming(t *testing.T, dir string, f fixture) *Client {
	t.Helper()
	c := waveClient(t, "", f)
	c.shelf.Download = false
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	return c
}

func waveFolders(t *testing.T, dir string) int {
	t.Helper()
	found, err := filepath.Glob(waveFolder(storeRoot(dir), "*"))
	if err != nil {
		t.Fatal(err)
	}
	return len(found)
}

func serveWave(string, string, string, string, string) (*Reply, error) { return waveReply("genA") }

// Both apps remove the files first and close the client afterwards.
func TestSignOutLeavesNoWaveforms(t *testing.T) {
	for _, kind := range []string{"streaming", "downloads"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			started, finish := make(chan bool, 1), make(chan bool)
			slow := false
			fetch := func(string, string, string, string, string) (*Reply, error) {
				if slow {
					started <- true
					<-finish
				}
				return waveReply("genA")
			}
			var c *Client
			if kind == "streaming" {
				c = streaming(t, dir, fetch)
			} else {
				c = waveClient(t, dir, fetch)
			}
			sessions := NewSessions(&testVault{}, dir)
			sessions.Remember(c)
			if !shaped(c.Waveform("a", "genA")) || waveFolders(t, dir) != 1 {
				t.Fatal("setup")
			}
			os.Remove(c.waveFile("genA"))
			slow = true
			result := make(chan string)
			go func() { result <- c.Waveform("a", "genA") }()
			<-started
			if err := sessions.Forget(); err != nil {
				t.Fatal(err)
			}
			if err := sessions.RemoveDownloads(); err != nil {
				t.Fatal(err)
			}
			close(finish)
			<-result
			if c.Closed() || waveFolders(t, dir) != 0 {
				t.Fatal("a late answer brought the folder back")
			}
		})
	}
	// The vault is empty after an expired login, so the account is unknown.
	dir := t.TempDir()
	c := waveClient(t, dir, serveWave)
	keep(t, c, "a")
	if !shaped(c.Waveform("a", "genA")) {
		t.Fatal("setup")
	}
	c.Disconnect()
	saved, err := OpenSaved(dir)
	if err != nil || !shaped(saved.Waveform("a", "genA")) {
		t.Fatal("offline", err)
	}
	sessions := NewSessions(&testVault{}, dir)
	if sessions.Forget() != nil || sessions.RemoveDownloads() != nil || waveFolders(t, dir) != 0 {
		t.Fatal("kept files of an unknown account")
	}
	// Storage that paused at sign-in keeps the folder. Signing out clears it.
	c = waveClient(t, dir, serveWave)
	if !shaped(c.Waveform("a", "genA")) {
		t.Fatal("setup")
	}
	c.Disconnect()
	if os.WriteFile(filepath.Join(storeRoot(dir), "index"), []byte("{"), 0600) != nil {
		t.Fatal("setup")
	}
	c = waveClient(t, "", serveWave)
	c.EnableDownloads(dir)
	if !c.StoragePaused() || waveFolders(t, dir) != 1 || c.EraseDownloads() != nil || waveFolders(t, dir) != 0 {
		t.Fatal("paused storage kept waveforms after sign-out")
	}
	// Without a session at all.
	c = streaming(t, dir, serveWave)
	if !shaped(c.Waveform("a", "genA")) || c.EraseDownloads() != nil || waveFolders(t, dir) != 0 {
		t.Fatal("erase")
	}
}

func TestAccountSwitchAndWaveforms(t *testing.T) {
	dir := t.TempDir()
	c := streaming(t, dir, serveWave)
	sessions := NewSessions(&testVault{}, dir)
	sessions.Remember(c)
	if !shaped(c.Waveform("a", "genA")) {
		t.Fatal("setup")
	}
	d := waveClient(t, "", serveWave)
	d.login.UserID, d.shelf.Download = "second", false
	if err := d.EnableDownloads(dir); err != nil || waveFolders(t, dir) != 1 || len(waveNames(d.waveDir)) != 0 {
		t.Fatal("kept the other account", err)
	}
	if !shaped(d.Waveform("a", "genA")) || waveFolders(t, dir) != 1 {
		t.Fatal("second account")
	}
	// The old client is still open, and the session still names it.
	c.waves = waveMemory{}
	if !shaped(c.Waveform("a", "genA")) || c.EraseDownloads() != nil {
		t.Fatal("old client")
	}
	c.Close()
	if c.EnableDownloads(dir) == nil {
		t.Fatal("closed client")
	}
	if _, err := os.Stat(d.waveFile("genA")); err != nil || !d.ownsWaves() || waveFolders(t, dir) != 1 {
		t.Fatal("an old login touched the new one", err)
	}
	// Not even once the new one has let go of the folder.
	d.Disconnect()
	if c.EraseDownloads() != nil || waveFolders(t, dir) != 1 {
		t.Fatal("erased files of a newer login")
	}
	if d.EraseDownloads() != nil || waveFolders(t, dir) != 0 {
		t.Fatal("the newest login can still erase")
	}
	// Unprepared or damaged storage still removes the other account.
	for _, broken := range []string{"unprepared", "damaged"} {
		root := storeRoot(dir)
		os.MkdirAll(filepath.Join(root, "waveforms"), 0700)
		os.WriteFile(filepath.Join(root, "index"), []byte("{"), 0600)
		foreign := waveFolder(root, strings.Repeat("b", 64))
		if os.Mkdir(foreign, 0700) != nil || os.WriteFile(filepath.Join(foreign, "file"), nil, 0600) != nil || waveFolders(t, dir) != 1 {
			t.Fatal("setup")
		}
		e := waveClient(t, "", serveWave)
		e.login.UserID = broken
		if broken == "unprepared" {
			os.RemoveAll(root)
			e.StorageUnavailable(dir)
		} else {
			e.EnableDownloads(dir)
		}
		_, old := os.Stat(filepath.Join(root, "waveforms"))
		if waveFolders(t, dir) != 0 || e.ownsWaves() || !shaped(e.Waveform("a", "genA")) || waveFolders(t, dir) != 0 || old == nil {
			t.Fatal(broken)
		}
	}
}

func TestSwitchStopsWhenWaveformsCannotBeRemoved(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores permissions")
	}
	dir := t.TempDir()
	c := streaming(t, dir, serveWave)
	if !shaped(c.Waveform("a", "genA")) || os.Chmod(c.waveDir, 0500) != nil {
		t.Fatal("setup")
	}
	defer os.Chmod(c.waveDir, 0700)
	d := waveClient(t, "", serveWave)
	d.login.UserID, d.shelf.Download = "second", false
	if err := d.EnableDownloads(dir); err != storageError || d.ownsWaves() {
		t.Fatal("shared a device with another account's files", err)
	}
	// The same for the old folder, whether the index names another account or
	// is damaged and names nobody.
	for _, index := range []string{"another account", "damaged"} {
		dir := t.TempDir()
		waveClient(t, dir, serveWave).Disconnect()
		old := filepath.Join(storeRoot(dir), "waveforms")
		if os.Mkdir(old, 0700) != nil || os.WriteFile(filepath.Join(old, "file"), nil, 0600) != nil ||
			index == "damaged" && os.WriteFile(filepath.Join(storeRoot(dir), "index"), []byte("{"), 0600) != nil || os.Chmod(old, 0500) != nil {
			t.Fatal("setup")
		}
		defer os.Chmod(old, 0700)
		for _, prepared := range []bool{true, false} {
			e := waveClient(t, "", serveWave)
			e.login.UserID = "third"
			if err := e.enableDownloads(dir, prepared); err != storageError || e.ownsWaves() {
				t.Fatal("left files of another account", index, prepared, err)
			}
		}
	}
}

func TestMoveKeepsWhatItCannotMove(t *testing.T) {
	dir := t.TempDir()
	c := waveClient(t, dir, serveWave)
	keep(t, c, "a")
	if !shaped(c.Waveform("a", "genA")) {
		t.Fatal("setup")
	}
	folder, old := c.waveDir, filepath.Join(storeRoot(dir), "waveforms")
	name := filepath.Base(c.waveFile("genA"))
	c.Disconnect()
	// The new folder already has another file, and the old one has ours.
	other := filepath.Join(folder, strings.Repeat("a", 64))
	if os.Mkdir(old, 0700) != nil || os.Rename(filepath.Join(folder, name), filepath.Join(old, name)) != nil || os.WriteFile(other, nil, 0600) != nil {
		t.Fatal("setup")
	}
	saved, err := OpenSaved(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()
	_, gone := os.Stat(old)
	if _, err := os.Stat(other); err != nil || gone == nil || !shaped(saved.Waveform("a", "genA")) {
		t.Fatal("lost a waveform while moving", err)
	}
}

func TestWaveformsMoveOutOfTheStore(t *testing.T) {
	for _, first := range []string{"online", "offline", "lost permission", "another account"} {
		t.Run(first, func(t *testing.T) {
			dir := t.TempDir()
			c := waveClient(t, dir, serveWave)
			keep(t, c, "a")
			if !shaped(c.Waveform("a", "genA")) {
				t.Fatal("setup")
			}
			old := filepath.Join(storeRoot(dir), "waveforms")
			if err := os.Rename(c.waveDir, old); err != nil {
				t.Fatal(err)
			}
			c.Disconnect()
			var next *Client
			if first == "offline" {
				var err error
				if next, err = OpenSaved(dir); err != nil {
					t.Fatal(err)
				}
				defer next.Close()
			} else {
				next = waveClient(t, "", func(string, string, string, string, string) (*Reply, error) { return nil, offline })
				if first == "lost permission" {
					next.shelf.Download = false
				}
				if first == "another account" {
					next.login.UserID = "second"
				}
				if err := next.EnableDownloads(dir); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(old); err == nil || shaped(next.Waveform("a", "genA")) != (first != "another account") {
				t.Fatal("old folder", err)
			}
		})
	}
}

func TestLosingDownloadsKeepsWaveforms(t *testing.T) {
	c := waveClient(t, t.TempDir(), serveWave)
	keep(t, c, "a")
	if !shaped(c.Waveform("a", "genA")) {
		t.Fatal("setup")
	}
	c.shelf.Download = false
	if refreshed(t, c); c.cache.Load() != nil {
		t.Fatal("kept the downloads")
	}
	if _, err := os.Stat(c.waveFile("genA")); err != nil || !c.ownsWaves() {
		t.Fatal("lost", err)
	}
	// A recording that is gone at the next launch goes, without a store too.
	dir := filepath.Dir(c.waveRoot)
	c.Disconnect()
	c = waveClient(t, "", serveWave)
	c.shelf.Download, c.shelf.find("a").Generation = false, "genB"
	if err := c.EnableDownloads(dir); err != nil {
		t.Fatal(err)
	}
	if files := waveNames(c.waveDir); len(files) != 0 {
		t.Fatal("kept a withdrawn recording")
	}
}

func TestPausedStorageAndOfflineListKeepWaveforms(t *testing.T) {
	dir := t.TempDir()
	c := waveClient(t, dir, serveWave)
	// "b" was only shown. The offline list doesn't know it.
	b := *c.shelf.find("a")
	b.ID, b.Generation, b.Pair, b.Waveform = "b", "genB", "", "/v1/waveforms/b"
	c.shelf.byID["b"] = len(c.shelf.Items)
	c.shelf.Items = append(c.shelf.Items, b)
	keep(t, c, "a")
	disk.Lock()
	saved := c.saveWave(&waveform{1, "genB", 70, 500, -60, 1000, waveLevels()})
	disk.Unlock()
	if !saved || !shaped(c.Waveform("a", "genA")) {
		t.Fatal("setup")
	}
	folder := c.waveDir
	c.Disconnect()
	local, err := OpenSaved(dir)
	if err != nil {
		t.Fatal(err)
	}
	local.Close()
	if files := waveNames(folder); len(files) != 2 {
		t.Fatal("cleaned up against the list of downloads", len(files))
	}
	c = waveClient(t, dir, serveWave)
	disk.Lock()
	c.pauseStorage(c.cache.Load())
	disk.Unlock()
	c.shelf.find("a").Generation = "genC"
	c.transport = fixture(func(string, string, string, string, string) (*Reply, error) { return waveReply("genC") })
	if !shaped(c.Waveform("a", "genC")) || c.ownsWaves() {
		t.Fatal("paused storage")
	}
	if files := waveNames(folder); len(files) != 1 {
		t.Fatal("wrote while paused", len(files))
	}
	if _, err := os.Stat(filepath.Join(folder, hashName("waveform:genA"))); err != nil {
		t.Fatal("removed while paused", err)
	}
}

func TestBooksInProgressAreFetched(t *testing.T) {
	for _, download := range []bool{true, false} {
		t.Run(fmt.Sprint("download ", download), func(t *testing.T) {
			var asked []string
			c := waveClient(t, "", func(path, _, _, _, _ string) (*Reply, error) {
				if strings.HasPrefix(path, "covers/") {
					return &Reply{Code: 404}, nil // fetched after the waveforms
				}
				asked = append(asked, strings.TrimPrefix(path, "waveforms/"))
				return waveReply("gen-" + asked[len(asked)-1])
			})
			for i, id := range []string{"early", "late", "done", "reset", "unready"} {
				b := *c.shelf.find("a")
				b.ID, b.Generation, b.Pair, b.Waveform = id, "gen-"+id, "", "/v1/waveforms/"+id
				b.Place = place{Seconds: 5, Updated: int64(10 + i), Finished: id == "done"}
				if id == "reset" {
					b.Place.Seconds = 0
				}
				if id == "unready" {
					b.Waveform = ""
				}
				c.shelf.byID[id] = len(c.shelf.Items)
				c.shelf.Items = append(c.shelf.Items, b)
			}
			c.shelf.Download = download
			if err := c.EnableDownloads(t.TempDir()); err != nil {
				t.Fatal(err)
			}
			if s := c.cache.Load(); s != nil {
				s.Settings = policy{}
			}
			pump(t, c, false, true, true)
			pump(t, c, true, true, false)
			if len(asked) != 0 {
				t.Fatal("ignored Wi-Fi or playback", asked)
			}
			for range 5 {
				pump(t, c, true, false, true)
			}
			if !slices.Equal(asked, []string{"late", "early"}) {
				t.Fatal(asked)
			}
			// At the limit it stops, instead of fetching what it then removes.
			waveBudgetOf(t, 1)
			disk.Lock()
			os.Remove(c.waveFile("gen-early"))
			disk.Unlock()
			for range 5 {
				pump(t, c, true, false, true)
			}
			if len(asked) != 2 {
				t.Fatal("looped at the limit", asked)
			}
		})
	}
}

func TestBackgroundFetchDoesNotOverlap(t *testing.T) {
	started, finish := make(chan bool, 4), make(chan bool)
	c := streaming(t, t.TempDir(), func(string, string, string, string, string) (*Reply, error) {
		started <- true
		<-finish
		return waveReply("genA")
	})
	c.shelf.find("a").Place = place{Seconds: 5}
	done := make(chan bool)
	go func() { done <- c.RunDownloads(true, true, true) }()
	<-started
	if c.RunDownloads(true, true, true) || len(started) != 0 {
		t.Fatal("overlapped")
	}
	close(finish)
	if <-done || !shaped(c.Waveform("a", "genA")) {
		t.Fatal("lost")
	}
}
