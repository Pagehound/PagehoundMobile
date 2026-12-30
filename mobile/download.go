package mobile

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Pagehound fingerprints a track with its length and the lowercase SHA-256
// of each 512 KiB block. The last block may be short.
const blockSize = 512 << 10

func newDigest(n int64) hash.Hash        { h := sha256.New(); fmt.Fprintf(h, "%d:", n); return h }
func addBlock(h hash.Hash, data []byte)  { fmt.Fprintf(h, "%x", sha256.Sum256(data)) }
func trackPath(dir string, i int) string { return filepath.Join(dir, strconv.Itoa(i)) }
func stageKey(b edition) string          { return "stage:" + b.ID + ":" + b.Generation }
func bytesOf(b edition) int64 {
	var total int64
	for _, t := range b.Tracks {
		if t.Bytes <= 0 || t.Bytes > 1<<42-total {
			return 0
		}
		total += t.Bytes
	}
	return total
}

type transfer struct {
	key                 string
	b, mate             edition
	index               int
	total, done, offset int64
	digest              hash.Hash
}

func (s *store) automatic(kind string) bool {
	switch kind {
	case "epub":
		return s.Settings.EPUB
	case "audio":
		return s.Settings.Audio
	case "timing":
		return s.Settings.Timing
	}
	return false
}
func (s *store) timingReady(b edition) bool {
	e, a := s.Books[b.ID].Book, s.Books[b.Pair].Book
	return e.ID != "" && a.ID != "" && b.Kind == "epub" && keyPattern.MatchString(b.MapID) && e.MapID == b.MapID && a.MapID == b.MapID && a.Pair == b.ID
}
func (s *store) eligible(b edition, key string) bool {
	if b.ID == "" {
		return false
	}
	kind := b.Kind
	if strings.HasPrefix(key, timingPrefix) {
		if !s.timingReady(b) || s.Maps[b.ID].ID != "" {
			return false
		}
		kind = "timing"
	} else if _, ok := s.Books[b.ID]; ok {
		return false
	}
	if s.Manual[key] {
		return true
	}
	return s.wifi && s.automatic(kind) && !s.Skip[key] && s.idle && (kind != "timing" || s.charging)
}
func (s *store) manualReady(lib *library) bool {
	for key := range s.Manual {
		b := lib.find(strings.TrimPrefix(key, timingPrefix))
		if b != nil && s.eligible(*b, key) {
			return true
		}
	}
	return false
}
func (s *store) next(lib *library) *transfer {
	if t := s.current; t != nil && s.eligible(t.b, t.key) && (s.Manual[t.key] || !s.manualReady(lib)) {
		return t
	}
	var pick *transfer
	best := -1
	for i := range lib.Items {
		b := &lib.Items[i]
		for _, key := range []string{b.ID, timingPrefix + b.ID} {
			if !s.eligible(*b, key) {
				continue
			}
			rank := 0
			if b.Place.Updated > 0 && !b.Place.Finished {
				rank++
			}
			if s.Manual[key] {
				rank += 4
			}
			if rank <= best {
				continue
			}
			pick = &transfer{key: key, b: *b, total: bytesOf(*b)}
			if mate := lib.find(b.Pair); mate != nil {
				pick.mate = *mate
			}
			if b.ID != key {
				pick.mate = s.Books[b.Pair].Book
				pick.total = 32 << 20
			}
			best = rank
		}
	}
	s.current = pick
	return pick
}
func hasRoom(path string, need int64) bool {
	var st syscall.Statfs_t
	return syscall.Statfs(path, &st) == nil && int64(st.Bavail)*int64(st.Bsize) >= 1<<30+need
}
func (c *Client) SetAutomatic(kind string, on bool) error {
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.valid(time.Now().Unix()) || c.Closed() {
		return locked
	}
	old := s.Settings
	switch kind {
	case "epub":
		s.Settings.EPUB = on
	case "audio":
		s.Settings.Audio = on
	case "timing":
		s.Settings.Timing = on
	default:
		return invalid
	}
	if err := s.save(); err != nil {
		s.Settings = old
		return err
	}
	s.current = nil
	s.notice = ""
	s.retry = time.Time{}
	return nil
}

// An explicit removal is an exception to the automatic policy. Only a
// subsequent explicit download clears that exception for this edition.
func (c *Client) Download(key string, save bool) error {
	id := strings.TrimPrefix(key, timingPrefix)
	c.mu.RLock()
	defer c.mu.RUnlock()
	b := c.shelf.find(id)
	if b == nil || !c.shelf.Download || c.Closed() || c.stale.Load() {
		return denied
	}
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.valid(time.Now().Unix()) {
		return locked
	}
	if s.local {
		return onlineOnly
	}
	if save {
		if key != id && !s.timingReady(*b) {
			return bothFiles
		}
		if key == id && s.Books[id].Book.ID != "" || key != id && s.Maps[id].ID != "" {
			return nil
		}
		s.Manual[key] = true
		delete(s.Skip, key)
	} else {
		if key == id {
			companion := s.Pending[b.Pair].Progress
			if _, pending := s.Pending[id]; pending || companion != nil && companion.Both {
				return errors.New("Review this book’s offline place before removing the download.")
			}
			delete(s.Books, id)
			c.trimWaves()
			if os.RemoveAll(s.path(stageKey(*b))) != nil {
				return storageError
			}
		}
		if os.RemoveAll(s.path(key)) != nil {
			return storageError
		}
		ebook := id
		if b.Kind == "audio" {
			ebook = b.Pair
		}
		if ebook != "" {
			delete(s.Maps, ebook)
			delete(s.Manual, timingPrefix+ebook)
			if os.RemoveAll(s.path(timingPrefix+ebook)) != nil {
				return storageError
			}
		}
		delete(s.Manual, key)
		s.Skip[key] = true
	}
	s.current = nil
	s.retry = time.Time{}
	s.notice = ""
	return s.save()
}

// Called off the UI thread while the app is active. Only one window at a
// time, with no network work under the storage or library lock. The native
// lifecycle refreshes power, Wi-Fi and usage before scheduling another batch.
func (c *Client) RunDownloads(wifi, charging, idle bool) bool {
	if c.Offline() || !c.work.TryLock() {
		return false
	}
	defer c.work.Unlock()
	s := c.cache.Load()
	if s == nil {
		// Streaming accounts save no books, only their waveforms.
		c.fetchMissingWave(wifi && idle)
		return false
	}
	deadline := time.Now().Add(400 * time.Millisecond)
	for n := 0; n < 16; n++ {
		c.mu.RLock()
		disk.Lock()
		s.wifi, s.charging, s.idle = wifi, charging, idle
		if !s.valid(time.Now().Unix()) || c.Closed() || c.stale.Load() || !c.shelf.Download || time.Now().Before(s.retry) {
			disk.Unlock()
			c.mu.RUnlock()
			return false
		}
		t := s.next(&c.shelf)
		c.mu.RUnlock()
		if t == nil {
			disk.Unlock()
			c.fetchMissingWave(wifi && idle)
			return false
		}
		if t.done == 0 && !s.roomForBook(s.remaining(t)) {
			s.notice = noSpace.Error()
			s.retry = time.Now().Add(30 * time.Second)
			disk.Unlock()
			return false
		}
		disk.Unlock()
		err := c.step(s, t)
		var cover []byte
		if err == nil && t.index == len(t.b.Tracks) && t.key == t.b.ID {
			cover, _ = c.CoverScoped(t.b.ID, t.b.Library, t.b.Visibility)
		}
		// Use the newest place and pairing, even when a save landed during a download.
		c.mu.RLock()
		disk.Lock()
		if s.current == t && t.index == len(t.b.Tracks) {
			if row := c.shelf.find(t.b.ID); row != nil {
				t.b = *row
			}
			if mate := c.shelf.find(t.b.Pair); mate != nil {
				t.mate = *mate
			}
		}
		c.mu.RUnlock()
		if s.current != t || !s.valid(time.Now().Unix()) || c.Closed() || c.stale.Load() {
			if s.current == t {
				s.current = nil
			}
			disk.Unlock()
			return false
		}
		if err != nil {
			s.notice = err.Error()
			s.retry = time.Now().Add(20 * time.Second)
			if err == denied {
				// Denied file access invalidates the offline lease until a verified catalog refresh.
				s.lock()
			}
			if err == invalid || err == denied || err == conflict || err == missing {
				os.RemoveAll(s.path(stageKey(t.b)))
				delete(s.Manual, t.key)
				s.Skip[t.key] = true
				_ = s.save()
			}
			s.current = nil
			disk.Unlock()
			return false
		}
		s.notice = ""
		if t.index == len(t.b.Tracks) {
			if len(cover) > 0 && hasRoom(s.root, int64(len(cover))) {
				path := filepath.Join(s.path(stageKey(t.b)), "cover")
				if os.WriteFile(path, cover, 0600) != nil {
					os.Remove(path)
				}
			}
			if err = s.finish(t); err != nil {
				s.notice = err.Error()
				s.retry = time.Now().Add(30 * time.Second)
			}
			s.current = nil
			disk.Unlock()
			if err == nil && t.key == t.b.ID && t.b.Kind == "audio" {
				// Storage may have been full when this was last opened.
				c.waves.forget(t.b.Generation)
				disk.Lock()
				c.waveFull = false // this one no longer counts
				disk.Unlock()
				c.Waveform(t.b.ID, t.b.Generation)
			}
			return err == nil
		}
		disk.Unlock()
		if time.Now().After(deadline) {
			break
		}
	}
	return true
}
func (c *Client) step(s *store, t *transfer) error {
	if t.key != t.b.ID {
		r, err := c.request("/v1/maps/"+t.b.MapID, "", "", "", 32<<20)
		if err != nil {
			return err
		}
		var m cueMap
		if json.Unmarshal(r.Data, &m) != nil || !m.valid(t.b, t.mate) {
			return invalid
		}
		disk.Lock()
		defer disk.Unlock()
		if !s.valid(time.Now().Unix()) || s.current != t || c.Closed() || c.stale.Load() {
			return conflict
		}
		if os.WriteFile(s.path(stageKey(t.b)), r.Data, 0600) != nil {
			return storageError
		}
		t.done = int64(len(r.Data))
		t.index = len(t.b.Tracks)
		return nil
	}
	tr := t.b.Tracks[t.index]
	if t.total == 0 {
		return invalid
	}
	n := min(int64(blockSize), tr.Bytes-t.offset)
	dir := s.path(stageKey(t.b))
	path := trackPath(dir, t.index)
	// Resume only whole blocks from the same generation. Rehash staged
	// bytes exactly like freshly received blocks before trusting any part.
	disk.Lock()
	if s.current != t || !s.owns() || c.Closed() || c.stale.Load() {
		disk.Unlock()
		return conflict
	}
	if t.digest == nil {
		t.digest = newDigest(tr.Bytes)
	}
	var data []byte
	if f, err := os.Open(path); err == nil {
		buf := make([]byte, n)
		if _, err = f.ReadAt(buf, t.offset); err == nil {
			data = buf
		}
		f.Close()
	}
	disk.Unlock()
	fromNetwork := data == nil
	if fromNetwork {
		var err error
		data, err = c.remoteRange(t.b, t.index, t.offset, n, "files")
		if err != nil {
			return err
		}
	}
	disk.Lock()
	defer disk.Unlock()
	if !s.valid(time.Now().Unix()) || s.current != t || c.Closed() || c.stale.Load() {
		return conflict
	}
	if fromNetwork {
		if !s.roomForBook(n) {
			return noSpace
		}
		if os.MkdirAll(dir, 0700) != nil {
			return storageError
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0600)
		if err != nil {
			return storageError
		}
		_, err = f.WriteAt(data, t.offset)
		if err == nil && t.offset+n == tr.Bytes {
			err = f.Sync()
		}
		if f.Close() != nil || err != nil {
			return storageError
		}
	}
	addBlock(t.digest, data)
	t.offset += n
	t.done += n
	if t.offset == tr.Bytes {
		st, err := os.Stat(path)
		if err != nil || st.Size() != tr.Bytes || fmt.Sprintf("%x", t.digest.Sum(nil)) != tr.SHA256 {
			return invalid
		}
		t.index++
		t.offset = 0
		t.digest = nil
	}
	return nil
}
func (s *store) remaining(t *transfer) int64 {
	n := t.total
	if t.key == t.b.ID {
		for i, tr := range t.b.Tracks {
			if st, err := os.Stat(trackPath(s.path(stageKey(t.b)), i)); err == nil {
				n -= min(tr.Bytes, st.Size())
			}
		}
	}
	return n
}

func (s *store) finish(t *transfer) error {
	b := t.b
	if os.Rename(s.path(stageKey(b)), s.path(t.key)) != nil {
		return storageError
	}
	if t.key != b.ID {
		s.Maps[b.ID] = savedMap{b.MapID, b.Pair, b.Generation, t.mate.Generation, t.done}
	} else {
		s.Books[b.ID] = snapshot(b, &t.mate, t.done)
	}
	delete(s.Manual, t.key)
	if err := s.save(); err != nil {
		if t.key == b.ID {
			delete(s.Books, b.ID)
		} else {
			delete(s.Maps, b.ID)
		}
		os.RemoveAll(s.path(t.key))
		return err
	}
	return nil
}

type asset struct {
	Key, Title, State, Reason string
	Size, Received            int64
}
type downloadView struct {
	Settings           policy
	Count, TimingCount int
	Bytes, Until       int64
	Offline            bool
	Notice             string
	Assets             []asset
	Pending            []comparison
}

func (c *Client) Downloads(id string) string {
	if c.AccessChanged() {
		return ""
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.owns() {
		return ""
	}
	v := downloadView{Settings: s.Settings, Count: len(s.Books), TimingCount: len(s.Maps), Until: s.Until, Offline: s.local, Notice: s.notice}
	for _, b := range s.Books {
		v.Bytes += b.Size
	}
	for _, m := range s.Maps {
		v.Bytes += m.Size
	}
	if id == "" {
		for key, p := range s.Pending {
			if b := c.shelf.find(key); p.matches(b) {
				v.Pending = append(v.Pending, s.comparison(*b, c.shelf.find(b.Pair), p))
			} else if !s.local {
				v.Pending = append(v.Pending, s.unavailablePlace(key, p))
			}
		}
		sort.Slice(v.Pending, func(i, j int) bool { return v.Pending[i].ID < v.Pending[j].ID })
		if t := s.current; t != nil {
			v.Assets = append(v.Assets, asset{t.key, t.b.Title, "Downloading", "", t.total, t.done})
		}
		return encode(v)
	}
	b := c.shelf.find(id)
	if b == nil {
		return ""
	}
	e, a := b, c.shelf.find(b.Pair)
	if b.Kind == "audio" {
		e, a = a, b
	}
	add := func(key, kind, name string, size int64, saved bool) {
		row := asset{Key: key, Title: name, Size: size}
		switch {
		case saved:
			row.State = "Downloaded"
		case s.local:
			return
		case s.current != nil && s.current.key == key:
			row.State = "Downloading"
			row.Received = s.current.done
		case s.Manual[key]:
			row.State = "Queued"
		case kind == "timing" && !s.timingReady(*e):
			row.Reason = "Requires both downloads"
		case s.automatic(kind) && !s.Skip[key]:
			row.State = "Automatic"
			switch {
			case !s.wifi:
				row.Reason = "Waiting for unmetered Wi-Fi"
			case !s.idle:
				row.Reason = "Waiting for a break in reading or playback"
			case kind == "timing" && !s.charging:
				row.Reason = "Waiting for charging"
			}
		}
		v.Assets = append(v.Assets, row)
	}
	if e != nil {
		add(e.ID, "epub", "EPUB", bytesOf(*e), s.Books[e.ID].Book.ID != "")
	}
	if a != nil {
		add(a.ID, "audio", "Audiobook", bytesOf(*a), s.Books[a.ID].Book.ID != "")
	}
	if e != nil && a != nil && e.MapID != "" {
		m := s.Maps[e.ID]
		add(timingPrefix+e.ID, "timing", "Read Along timing", m.Size, m.matches(e, a))
	}
	return encode(v)
}

// DownloadAlert is the only storage status shown outside Downloads.
func (c *Client) DownloadAlert(id string) string {
	if c.StoragePaused() {
		return "Downloads paused. Check storage in Downloads."
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.owns() {
		return ""
	}
	b := c.shelf.find(id)
	var pending, paired bool
	if b != nil {
		_, pending = s.Pending[b.ID]
		_, paired = s.Pending[b.Pair]
	}
	if !s.local && len(s.Pending) > 0 && (id == "" || pending || paired) {
		return "Review your offline place in Downloads"
	}
	if s.notice != "" {
		return s.notice
	}
	if s.Until-time.Now().Unix() < 86400 && len(s.Books) > 0 {
		return "Sign in soon to keep your downloads available."
	}
	return ""
}
