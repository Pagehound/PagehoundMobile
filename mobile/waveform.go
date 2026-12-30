package mobile

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	waveBars  = 96 // the same width in every Pagehound app
	waveLimit = 2 << 20
	waveCount = 64 // files kept for recordings that aren't downloaded
)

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
	b, s := c.waveOwner(id, generation)
	switch {
	case b == nil:
		return "" // access or the recording changed while waiting
	case s == nil:
		c.waves.hold(generation, shape, always)
	case s.saveWaveform(&w):
		c.waves.forget(generation)
	default:
		// Still draw it, but don't download it again for every view.
		c.waves.hold(generation, shape, time.Now().Unix()+300)
	}
	return shape
}

// Call with c.mu and disk held. The store is nil without download permission.
func (c *Client) waveOwner(id, generation string) (*edition, *store) {
	b, s := c.shelf.find(id), c.cache.Load()
	if b == nil || b.Kind != "audio" || b.Generation != generation || c.Closed() || c.AccessChanged() ||
		s != nil && (!s.valid(time.Now().Unix()) || s.local && s.Books[id].Book.Generation != generation) {
		return nil, nil
	}
	return b, s
}

func (c *Client) savedWaveform(id, generation string) (shape, path string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	b, s := c.waveOwner(id, generation)
	if b == nil {
		return "", ""
	}
	if s != nil {
		var w waveform
		name := s.wavePath(generation)
		if st, err := os.Stat(name); err == nil && st.Size() <= waveLimit {
			if data, err := os.ReadFile(name); err == nil && json.Unmarshal(data, &w) == nil && w.valid(generation) {
				return encode(bars(w.Levels, waveBars)), ""
			}
		}
	}
	return "", b.wavePath()
}

// A sibling of the saved editions, like artwork. Sign-out, an account
// switch and lost download permission remove it with everything else.
func (s *store) waveDir() string { return filepath.Join(s.root, "waveforms") }
func (s *store) wavePath(generation string) string {
	return filepath.Join(s.waveDir(), hashName("waveform:"+generation))
}

func (s *store) saveWaveform(w *waveform) bool {
	data := []byte(encode(w))
	if !hasRoom(s.root, int64(len(data))) {
		return false
	}
	if err := os.Mkdir(s.waveDir(), 0700); err != nil && !os.IsExist(err) {
		return false
	}
	tmp := filepath.Join(s.waveDir(), "new")
	if os.WriteFile(tmp, data, 0600) != nil || os.Rename(tmp, s.wavePath(w.Generation)) != nil {
		os.Remove(tmp)
		return false
	}
	s.trimWaveforms()
	return true
}

func (s *store) trimWaveforms() {
	saved := map[string]bool{}
	for _, b := range s.Books {
		saved[filepath.Base(s.wavePath(b.Book.Generation))] = true
	}
	files, _ := os.ReadDir(s.waveDir())
	var loose []os.FileInfo
	for _, f := range files {
		if st, err := f.Info(); err == nil && hexDigest.MatchString(f.Name()) && !saved[f.Name()] {
			loose = append(loose, st)
		}
	}
	slices.SortFunc(loose, func(a, b os.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	for _, st := range loose[min(waveCount, len(loose)):] {
		os.Remove(filepath.Join(s.waveDir(), st.Name()))
	}
}

// Called with disk held and the complete catalog. A file that can't be
// removed is tried again next time. It must never pause the downloads.
func (s *store) reconcileWaveforms(lib *library) {
	files, _ := os.ReadDir(s.waveDir())
	if len(files) == 0 {
		return
	}
	keep := map[string]bool{}
	for i := range lib.Items {
		if b := &lib.Items[i]; b.Kind == "audio" {
			keep[filepath.Base(s.wavePath(b.Generation))] = true
		}
	}
	for _, f := range files {
		if f.Name() == "new" || hexDigest.MatchString(f.Name()) && !keep[f.Name()] {
			os.Remove(filepath.Join(s.waveDir(), f.Name()))
		}
	}
	s.trimWaveforms()
}

// One downloaded audiobook that still needs its waveform, because it was
// saved by an earlier version or before the server had measured it. Call
// with c.mu and disk held.
func (c *Client) missingWaveform(s *store) *edition {
	for id, saved := range s.Books {
		b := c.shelf.find(id)
		if b == nil || b.Generation != saved.Book.Generation || b.wavePath() == "" {
			continue
		}
		if _, waiting, _ := c.waves.get(id, b.Generation); waiting {
			continue
		}
		if _, err := os.Stat(s.wavePath(b.Generation)); err != nil {
			row := *b
			return &row
		}
	}
	return nil
}
