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

// Answers with no file on disk. An empty shape is a retry limit, so a view
// or the download worker can ask on every poll without repeating a request.
type waveMemory struct {
	sync.Mutex
	entries map[string]waveEntry
}
type waveEntry struct {
	shape string
	until int64
}

const always = math.MaxInt64

func (m *waveMemory) get(generation string) (string, bool) {
	m.Lock()
	defer m.Unlock()
	e, ok := m.entries[generation]
	return e.shape, ok && time.Now().Unix() < e.until
}
func (m *waveMemory) put(generation, shape string, until int64) {
	m.Lock()
	defer m.Unlock()
	// Two views can ask at once. A late failure never replaces a shape.
	if e := m.entries[generation]; shape == "" && e.shape != "" && time.Now().Unix() < e.until {
		return
	}
	if m.entries == nil {
		m.entries = map[string]waveEntry{}
	}
	m.entries[generation] = waveEntry{shape, until}
}
func (m *waveMemory) forget(generation string) {
	m.Lock()
	defer m.Unlock()
	delete(m.entries, generation)
}

// The complete catalog may name a waveform again after an earlier failure.
func (m *waveMemory) retry() {
	m.Lock()
	defer m.Unlock()
	for generation, e := range m.entries {
		if e.shape == "" {
			delete(m.entries, generation)
		}
	}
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
	if shape, live := c.waves.get(generation); live {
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
		c.waves.put(generation, "", always)
		return ""
	default:
		c.waves.put(generation, "", time.Now().Unix()+60)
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
		c.waves.put(generation, shape, always)
	case s.saveWaveform(&w):
		c.waves.forget(generation)
	default:
		// Still draw it, but don't download it again for every view.
		c.waves.put(generation, shape, time.Now().Unix()+300)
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
		if !keep[f.Name()] {
			os.Remove(filepath.Join(s.waveDir(), f.Name()))
		}
	}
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
		if _, waiting := c.waves.get(b.Generation); waiting {
			continue
		}
		if _, err := os.Stat(s.wavePath(b.Generation)); err != nil {
			row := *b
			return &row
		}
	}
	return nil
}
