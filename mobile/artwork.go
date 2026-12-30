package mobile

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const (
	artBudget = 64 << 20
	artCount  = 512
	artMax    = 1 << 20
)

// The disposable thumbnail store is a sibling of the saved editions. The
// regular sign-out and account-switch purge owns both. No filename contains
// a server, book, user or author identifier.
type artEntry struct {
	size    int64
	written time.Time
}
type artIndex struct {
	entries map[string]artEntry
	bytes   int64
}

// Scanning/reading pictures should not block the audio range reader. Use
// disk only to validate ownership and commit individual filesystem changes.
// Lock order: pictures, c.mu, disk. Never acquire pictures under disk.
var pictures sync.Mutex

type CachedPicture struct {
	client   *Client
	owner    *store
	id, name string
	portrait bool
	revision uint64
	fresh    bool
}

func (s *store) artDir() string { return filepath.Join(s.root, "artwork") }

// Call with c.mu and disk held. OpenDownloads clears unavailable mates
// from the UI catalog, but the manifest still identifies the source pair.
func (p *CachedPicture) identity() string {
	c, s := p.client, p.owner
	if s == nil || c.AccessChanged() || c.Closed() || c.unverified.Load() || c.StoragePaused() ||
		!c.shelf.Download || c.cache.Load() != s || !s.valid(time.Now().Unix()) || p.revision != s.artRevision {
		return ""
	}
	if p.portrait {
		for _, b := range c.shelf.Items {
			for _, author := range b.Contributors {
				if author.ID == p.id {
					return s.portraitKey(p.id)
				}
			}
		}
		return ""
	}
	b := c.shelf.find(p.id)
	if b == nil {
		return ""
	}
	pair, gen, rev := b.Pair, "", int64(0)
	if s.local {
		saved, ok := s.Books[p.id]
		if !ok {
			return ""
		}
		pair, gen, rev = saved.Book.Pair, saved.OtherGeneration, saved.OtherAudienceRevision
	} else if mate := c.shelf.find(pair); mate != nil {
		gen, rev = mate.Generation, mate.AudienceRevision
	}
	return s.coverKey(b, pair, gen, rev)
}

func (s *store) portraitKey(id string) string {
	return hashName(encode([]string{s.Scope, "portrait", id}))
}
func (s *store) coverKey(b *edition, pair, gen string, rev int64) string {
	return hashName(encode([]string{s.Scope, "cover", b.ID, b.Generation, b.Library, strconv.FormatInt(b.AudienceRevision, 10), pair, gen, strconv.FormatInt(rev, 10)}))
}

// The disposable cache can also contain books never downloaded. After a
// complete authorized walk, remove stale artwork without needing to store a
// second catalog of titles or author IDs. Called with disk held.
func (s *store) reconcilePictures(lib *library) error {
	files, err := os.ReadDir(s.artDir())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return storageError
	}
	stale := map[string]bool{}
	for _, file := range files {
		if hexDigest.MatchString(file.Name()) {
			stale[file.Name()] = true
		}
	}
	for i := range lib.Items {
		if len(stale) == 0 {
			return nil
		}
		b := &lib.Items[i]
		var gen string
		var rev int64
		if mate := lib.find(b.Pair); mate != nil {
			gen, rev = mate.Generation, mate.AudienceRevision
		}
		delete(stale, s.coverKey(b, b.Pair, gen, rev))
		for _, author := range b.Contributors {
			if author.ID != "" {
				delete(stale, s.portraitKey(author.ID))
			}
		}
	}
	for name := range stale {
		if err := os.Remove(filepath.Join(s.artDir(), name)); err != nil && !os.IsNotExist(err) {
			return storageError
		}
		if s.art != nil {
			s.art.forget(name)
		}
	}
	return nil
}

// Picture is optional. Callers without offline permission still fetch
// images into memory normally.
func (c *Client) Picture(id string, portrait bool) *CachedPicture {
	if !keyPattern.MatchString(id) {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if s == nil {
		return nil
	}
	p := &CachedPicture{client: c, owner: s, id: id, portrait: portrait, revision: s.artRevision}
	p.name = p.identity()
	if p.name == "" {
		return nil
	}
	return p
}

func (p *CachedPicture) current(action func()) bool {
	p.client.mu.RLock()
	defer p.client.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	if p.name != p.identity() {
		return false
	}
	if action != nil {
		action()
	}
	return true
}

func (p *CachedPicture) path() string { return filepath.Join(p.owner.artDir(), p.name) }

func (p *CachedPicture) Read() []byte {
	pictures.Lock()
	defer pictures.Unlock()
	if !p.current(nil) {
		return nil
	}
	f, err := os.Open(p.path())
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > artMax {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, artMax+1))
	if err != nil || int64(len(b)) != st.Size() {
		return nil
	}
	since := time.Now().Add(-24 * time.Hour)
	if marker, err := os.Stat(filepath.Join(p.owner.artDir(), "refresh")); err == nil && marker.ModTime().After(since) {
		since = marker.ModTime()
	}
	if !p.current(func() { p.fresh = p.owner.local || st.ModTime().After(since) && !st.ModTime().After(time.Now()) }) {
		return nil
	}
	return b
}

func (p *CachedPicture) Fresh() bool { pictures.Lock(); defer pictures.Unlock(); return p.fresh }

// A deliberate library refresh marks old files stale instead of erasing
// them. They can still be used without connectivity.
func (c *Client) RefreshPictures() {
	pictures.Lock()
	defer pictures.Unlock()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if s == nil || s.local || c.Closed() || !s.valid(time.Now().Unix()) {
		return
	}
	s.artRevision++
	_ = os.WriteFile(filepath.Join(s.artDir(), "refresh"), []byte{1}, 0600)
}

func scanArt(dir string) *artIndex {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	index := &artIndex{entries: map[string]artEntry{}}
	for _, f := range files {
		if !hexDigest.MatchString(f.Name()) {
			continue
		}
		st, err := f.Info()
		if err != nil {
			return nil
		}
		index.entries[f.Name()] = artEntry{st.Size(), st.ModTime()}
		index.bytes += st.Size()
	}
	return index
}

func (a *artIndex) forget(name string) {
	a.bytes -= a.entries[name].size
	delete(a.entries, name)
}

func (a *artIndex) room(dir, name string, size int64) bool {
	for a.bytes-a.entries[name].size+size > artBudget || len(a.entries) >= artCount && a.entries[name].size == 0 {
		old := ""
		for k, v := range a.entries {
			if k != name && (old == "" || v.written.Before(a.entries[old].written)) {
				old = k
			}
		}
		if old == "" {
			return false
		}
		if err := os.Remove(filepath.Join(dir, old)); err != nil && !os.IsNotExist(err) {
			return false
		}
		a.forget(old)
	}
	return true
}

// Store is called only for successfully decoded thumbnails. Write to a
// private staging file and recheck the exact session and asset at rename.
func (p *CachedPicture) Store(data []byte) {
	if p.owner.local || len(data) == 0 || len(data) > artMax {
		return
	}
	pictures.Lock()
	defer pictures.Unlock()
	s := p.owner
	dir := s.artDir()
	var tmp *os.File
	var index *artIndex
	if !p.current(func() {
		if !hasRoom(s.root, int64(len(data))) {
			return
		}
		if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
			return
		}
		tmp, _ = os.OpenFile(filepath.Join(dir, "new"), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
		index = s.art
	}) || tmp == nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, err := tmp.Write(data)
	if tmp.Close() != nil || err != nil {
		return
	}
	if index == nil {
		index = scanArt(dir)
	}
	if index == nil {
		return
	}
	p.current(func() {
		if !index.room(dir, p.name, int64(len(data))) || os.Rename(tmp.Name(), p.path()) != nil {
			return
		}
		index.forget(p.name)
		index.entries[p.name] = artEntry{int64(len(data)), time.Now()}
		index.bytes += int64(len(data))
		s.art = index
	})
}

type PictureResult struct {
	Data      []byte
	Temporary bool
}

// FetchPicture distinguishes a live image from a network failure even
// without a disk cache. Never promote a pinned download to a fresh cover.
func (c *Client) FetchPicture(id string, portrait bool, cached *CachedPicture) *PictureResult {
	if c.Closed() || c.Offline() || cached != nil && (cached.client != c || cached.id != id || cached.portrait != portrait || !cached.current(nil)) {
		return nil
	}
	var data []byte
	var err error
	if portrait {
		data, err = c.Portrait(id)
	} else {
		data, err = c.cover(id, false, "", "")
	}
	if err == offline && cached != nil && !portrait {
		data, _ = c.savedCover(id)
	}
	if cached != nil && (err == missing || err == denied || err == gone) {
		pictures.Lock()
		defer pictures.Unlock()
		cached.current(func() {
			if os.Remove(cached.path()) == nil && cached.owner.art != nil {
				cached.owner.art.forget(cached.name)
			}
		})
	}
	if c.Closed() || err != nil && err != offline || cached != nil && !cached.current(nil) {
		return nil
	}
	return &PictureResult{Data: data, Temporary: err == offline}
}

// Called with disk held, only if the usual space check fails. Artwork
// is disposable. Never touch a downloaded edition or its pinned cover.
func (s *store) roomForBook(need int64) bool {
	if hasRoom(s.root, need) {
		return true
	}
	if _, err := os.Stat(s.artDir()); err != nil {
		return false
	}
	s.artRevision++
	s.art = nil
	_ = os.RemoveAll(s.artDir())
	return hasRoom(s.root, need)
}
