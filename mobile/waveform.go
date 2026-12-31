package mobile

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	waveBars  = 96 // the same width in every Pagehound app
	waveLimit = 2 << 20
)

// For recordings that aren't downloaded, about 2,000 ten-hour books.
var waveBudget int64 = 200 << 20

// The server's measured loudness. The same generation and version always
// has the same levels, so copies in two libraries share one file.
type waveform struct {
	Version           int
	Generation        string
	Seconds, BucketMs float64
	FloorDb           float64
	Count             int
	Levels            []byte
}

func (w *waveform) valid(generation string) bool {
	return w.Version == 1 && w.Generation == generation && w.Count > 0 && w.Count == len(w.Levels)
}

// Pagehound's shared reduction (docs/NATIVE.md, "Drawing a waveform"). Use
// the mean, since narration peaks are nearly constant. Stretch the book's
// own range, but never magnify differences below 6 dB.
func bars(levels []byte, n int) []float64 {
	if len(levels) == 0 || n <= 0 {
		return []float64{}
	}
	means := make([]float64, n)
	for i := range means {
		start := i * len(levels) / n
		part := levels[start:max(start+1, (i+1)*len(levels)/n)]
		sum := 0.0
		for _, v := range part {
			sum += float64(v)
		}
		means[i] = sum / float64(len(part))
	}
	sorted := slices.Sorted(slices.Values(means))
	high := sorted[n-1]
	low := min(sorted[n/20], high-25.5)
	for i, v := range means {
		if high == 0 {
			means[i] = 0
		} else {
			means[i] = .2 + .8*min(1, max(0, (v-low)/(high-low)))
		}
	}
	return means
}

// WaveformBars exposes the reduction to the native test suites.
func WaveformBars(levels []byte, count int) string { return encode(bars(levels, count)) }

// Answers with no file on disk. Shapes belong to a recording, whichever
// library its copies are in. A failure belongs to the edition that was asked
// for, and stops a view or the download worker from repeating it on every
// poll. The round changes when the catalog may have made a failure outdated.
type waveMemory struct {
	sync.Mutex
	shapes map[string]waveShape
	misses map[string]int64
	round  int
}
type waveShape struct {
	heights string
	until   int64
}

const always = math.MaxInt64

func missKey(id, generation string) string { return id + "\n" + generation }

func (m *waveMemory) get(id, generation string) (shape string, live bool, round int) {
	m.Lock()
	defer m.Unlock()
	now := time.Now().Unix()
	if s, ok := m.shapes[generation]; ok && now < s.until {
		return s.heights, true, m.round
	}
	return "", now < m.misses[missKey(id, generation)], m.round
}
func (m *waveMemory) hold(generation, heights string, until int64) {
	m.Lock()
	defer m.Unlock()
	if m.shapes == nil {
		m.shapes = map[string]waveShape{}
	}
	m.shapes[generation] = waveShape{heights, until}
}
func (m *waveMemory) forget(generation string) {
	m.Lock()
	defer m.Unlock()
	delete(m.shapes, generation)
}

// A failure that arrives after the catalog announced something new is stale.
func (m *waveMemory) miss(id, generation string, until int64, round int) {
	m.Lock()
	defer m.Unlock()
	if m.round != round {
		return
	}
	if m.misses == nil {
		m.misses = map[string]int64{}
	}
	m.misses[missKey(id, generation)] = until
}
func (m *waveMemory) announced(id, generation string) {
	m.Lock()
	defer m.Unlock()
	m.round++
	delete(m.misses, missKey(id, generation))
}
func (m *waveMemory) retry() {
	m.Lock()
	defer m.Unlock()
	m.round++
	m.misses = nil
}

func (b *edition) wavePath() string {
	if path := "/v1/waveforms/" + b.ID; b.Kind == "audio" && b.Waveform == path {
		return path
	}
	return ""
}

// Waveform returns 96 bar heights from 0 to 1 as JSON, or an empty string
// for an even line. Call it off the UI thread. It is only a picture, so a
// failure never locks the library, marks it stale or shows a message.
func (c *Client) Waveform(id, generation string) string {
	shape, path := c.savedWaveform(id, generation)
	if shape != "" || path == "" {
		return shape
	}
	shape, live, round := c.waves.get(id, generation)
	if live {
		return shape
	}
	r, err := c.request(path, "", "", "", waveLimit)
	var w waveform
	if err == nil && (json.Unmarshal(r.Data, &w) != nil || !w.valid(generation)) {
		err = invalid
	}
	switch err {
	case nil:
	case cancelled, expired, accessPending:
		return ""
	case missing, denied, invalid:
		c.waves.miss(id, generation, always, round)
		return ""
	default:
		c.waves.miss(id, generation, time.Now().Unix()+60, round)
		return ""
	}
	shape = encode(bars(w.Levels, waveBars))
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	switch {
	case c.waveRow(id, generation) == nil:
		return "" // access or the recording changed while waiting
	case !c.ownsWaves():
		c.waves.hold(generation, shape, always)
	case c.saveWave(&w):
		c.waves.forget(generation)
	default:
		// Still draw it, but don't download it again for every view.
		c.waves.hold(generation, shape, time.Now().Unix()+300)
	}
	return shape
}

// Call with c.mu and disk held. Offline access and a download store need a
// valid lease.
func (c *Client) listed(id string) *edition {
	s, now := c.cache.Load(), time.Now().Unix()
	if c.Closed() || c.AccessChanged() || s != nil && !s.valid(now) || c.leaseEnded(now) {
		return nil
	}
	return c.shelf.find(id)
}
func (c *Client) waveRow(id, generation string) *edition {
	if b := c.listed(id); b != nil && b.Kind == "audio" && b.Generation == generation {
		return b
	}
	return nil
}

func (c *Client) savedWaveform(id, generation string) (shape, path string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	b := c.waveRow(id, generation)
	if b == nil {
		return "", ""
	}
	if c.ownsWaves() {
		var w waveform
		name := c.waveFile(generation)
		if st, err := os.Stat(name); err == nil && st.Size() <= waveLimit {
			if data, err := os.ReadFile(name); err == nil && json.Unmarshal(data, &w) == nil && w.valid(generation) {
				// Books in use outlive ones nobody opened lately.
				if now := time.Now(); now.Sub(st.ModTime()) > time.Hour {
					_ = os.Chtimes(name, now, now)
				}
				return encode(bars(w.Levels, waveBars)), ""
			}
		}
	}
	return "", b.wavePath()
}

// Waveforms live beside the store, not in it, because an account that can
// only stream has no store. One client owns the folder at a time. Every
// function below needs disk held.
func waveFolder(root, account string) string { return root + ".waves-" + account }

func (c *Client) ownsWaves() bool { return c.waveDir != "" && disk.waves[c.waveRoot] == c }

// Number the logins. Only the newest one may erase the files, even after it
// gave up the folder or never had working storage.
func (c *Client) attachWaves(root string) {
	disk.logins[root]++
	c.waveRoot, c.waveLogin = root, disk.logins[root]
}
func (c *Client) claimWaves(root, account string) {
	displaceWaves(root)
	c.waveDir, c.waveFull = waveFolder(root, account), false
	c.thumbs.sizes = nil
	disk.waves[root] = c
}

// An offline library without its files must close, like a displaced store.
func displaceWaves(root string) {
	if old := disk.waves[root]; old != nil && old.local {
		old.leaseUntil.Store(0)
	}
	delete(disk.waves, root)
}
func (c *Client) releaseWaves() {
	if c.ownsWaves() {
		delete(disk.waves, c.waveRoot)
	}
}

// Remove every account's folder except one. No client can write to them
// afterwards without a new claim, even if its request is still running.
func sweepWaves(root, keep string) error {
	displaceWaves(root)
	files, err := os.ReadDir(filepath.Dir(root))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return storageError
	}
	for _, f := range files {
		path := filepath.Join(filepath.Dir(root), f.Name())
		if strings.HasPrefix(path, waveFolder(root, "")) && (keep == "" || path != waveFolder(root, keep)) && os.RemoveAll(path) != nil {
			err = storageError
		}
	}
	return err
}

// The session can still name an older login for a moment after a switch.
func (c *Client) eraseWaves() error {
	if c.waveRoot == "" || c.waveLogin != disk.logins[c.waveRoot] {
		return nil
	}
	return sweepWaves(c.waveRoot, "")
}

// The first release with waveforms kept them inside the store.
// A file that can't be moved stays while the store does, and is tried again.
// Another account's files must go, or the switch can't continue.
func (s *store) moveWaves(account string) error {
	old, folder := filepath.Join(s.root, "waveforms"), waveFolder(s.root, account)
	if s.Scope == "" || s.account() != account {
		if os.RemoveAll(old) != nil {
			return storageError
		}
		return nil
	}
	if os.Rename(old, folder) == nil {
		return nil
	}
	files, _ := os.ReadDir(old)
	for _, f := range files {
		if hexDigest.MatchString(f.Name()) {
			_ = os.Rename(filepath.Join(old, f.Name()), filepath.Join(folder, f.Name()))
		}
	}
	_ = os.Remove(filepath.Join(old, "new"))
	_ = os.Remove(old)
	return nil
}

func (c *Client) waveFile(generation string) string {
	return filepath.Join(c.waveDir, hashName("waveform:"+generation))
}

func (c *Client) saveWave(w *waveform) bool {
	data := []byte(encode(w))
	if !hasRoom(filepath.Dir(c.waveDir), int64(len(data))) {
		return false
	}
	if err := os.Mkdir(c.waveDir, 0700); err != nil && !os.IsExist(err) {
		return false
	}
	tmp := filepath.Join(c.waveDir, "new")
	if os.WriteFile(tmp, data, 0600) != nil || os.Rename(tmp, c.waveFile(w.Generation)) != nil {
		os.Remove(tmp)
		return false
	}
	c.trimWaves()
	return true
}

// The files of recordings that aren't downloaded, newest first.
func (c *Client) looseWaves() (loose []os.FileInfo, total int64) {
	saved := map[string]bool{}
	if s := c.cache.Load(); s != nil {
		for _, b := range s.Books {
			saved[filepath.Base(c.waveFile(b.Book.Generation))] = true
		}
	}
	files, _ := os.ReadDir(c.waveDir)
	for _, f := range files {
		if !hexDigest.MatchString(f.Name()) || saved[f.Name()] {
			continue
		}
		if st, err := f.Info(); err == nil {
			loose = append(loose, st)
			total += st.Size()
		}
	}
	slices.SortFunc(loose, func(a, b os.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	return loose, total
}

func (c *Client) trimWaves() {
	if !c.ownsWaves() {
		return
	}
	c.waveFull = false
	loose, total := c.looseWaves()
	for i := len(loose) - 1; i >= 0 && total > waveBudget; i-- {
		if os.Remove(filepath.Join(c.waveDir, loose[i].Name())) == nil {
			total -= loose[i].Size()
		}
	}
}

// Call with a complete catalog. A file that can't be removed is tried again
// next time. It must never pause the downloads.
func (c *Client) reconcileWaves(lib *library) {
	if !c.ownsWaves() {
		return
	}
	c.waveFull = false
	files, _ := os.ReadDir(c.waveDir)
	if len(files) == 0 {
		return
	}
	keep := map[string]bool{}
	for i := range lib.Items {
		if b := &lib.Items[i]; b.Kind == "audio" {
			keep[filepath.Base(c.waveFile(b.Generation))] = true
		}
	}
	for _, f := range files {
		if f.Name() == "new" || hexDigest.MatchString(f.Name()) && !keep[f.Name()] {
			os.Remove(filepath.Join(c.waveDir, f.Name()))
		}
	}
	c.trimWaves()
}

// Called by the download worker, one waveform or a few covers at a time.
func (c *Client) fetchPictures(allowed bool) {
	if !allowed || c.stale.Load() {
		return
	}
	c.mu.RLock()
	disk.Lock()
	b := c.missingWave()
	disk.Unlock()
	c.mu.RUnlock()
	if b != nil {
		c.Waveform(b.ID, b.Generation)
		return
	}
	c.fetchMissingThumbs()
}

// Downloads first, because they must work offline. Then the books that Home
// shows in progress, latest first. Stop before the limit, so the worker never
// fetches something that saving it would remove. Call with c.mu held too.
func (c *Client) missingWave() *edition {
	if !c.ownsWaves() || c.Closed() || c.AccessChanged() || !hasRoom(filepath.Dir(c.waveDir), waveLimit) {
		return nil
	}
	missing := func(b *edition) bool {
		if b == nil || b.wavePath() == "" {
			return false
		}
		if _, waiting, _ := c.waves.get(b.ID, b.Generation); waiting {
			return false
		}
		_, err := os.Stat(c.waveFile(b.Generation))
		return err != nil
	}
	if s := c.cache.Load(); s != nil {
		for id, saved := range s.Books {
			if b := c.shelf.find(id); b != nil && b.Generation == saved.Book.Generation && missing(b) {
				row := *b
				return &row
			}
		}
	}
	// Measuring takes a while, so remember that it was full until something
	// changes in the folder.
	if c.waveFull {
		return nil
	}
	var next *edition
	for i := range c.shelf.Items {
		b := &c.shelf.Items[i]
		if !b.Place.Finished && b.Place.Seconds > 0 && (next == nil || b.Place.Updated > next.Place.Updated) && missing(b) {
			next = b
		}
	}
	if next == nil {
		return nil
	}
	if _, total := c.looseWaves(); total > waveBudget/10*9 {
		c.waveFull = true
		return nil
	}
	row := *next
	return &row
}
