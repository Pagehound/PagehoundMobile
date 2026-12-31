package mobile

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// One store per installation. A stale session cannot commit a range, save
// a place or purge files after another login has taken ownership.
var disk = struct {
	sync.Mutex
	owners map[string]*store
	waves  map[string]*Client // who may use the waveforms beside a store
	logins map[string]int     // the newest login that attached to it
}{owners: map[string]*store{}, waves: map[string]*Client{}, logins: map[string]int{}}
var locked = errors.New("Connect to Pagehound to renew offline access.")
var storageError = errors.New("Couldn’t save on this device. Check available storage.")
var onlineOnly = errors.New("Sign in to Pagehound to use this feature.")
var noSpace = errors.New("Downloads paused. Keep at least 1 GB free.")
var bothFiles = errors.New("Download the EPUB and audiobook first.")

const leaseSeconds = 7 * 24 * 3600
const timingPrefix = "timing:"

type policy struct{ EPUB, Audio, Timing bool }
type savedBook struct {
	Book                  edition
	OtherGeneration       string
	OtherAudienceRevision int64
	OtherBase             int64
	Size                  int64
}
type savedMap struct {
	ID, Audio, EbookGeneration, AudioGeneration string
	Size                                        int64
}
type localPlace struct {
	Progress                                      *pendingProgress
	Generation                                    string
	Device                                        place
	Later                                         bool
	Base, OtherBase, PairRevision, FollowRevision int64
	AudienceRevision, OtherAudienceRevision       int64
	Pair, OtherGeneration, Request                string
}
type manifest struct {
	Scope, Account     string
	PrivateLibrariesV1 bool
	Until, Last        int64
	Locked             bool
	Settings           policy
	Books              map[string]savedBook
	Maps               map[string]savedMap
	Skip, Manual       map[string]bool
	Pending            map[string]localPlace
}
type store struct {
	art         *artIndex
	artRevision uint64
	manifest
	root                 string
	local                bool
	deferred             map[string]bool
	deadline             atomic.Int64
	lastSeen             atomic.Int64
	current              *transfer
	notice               string
	retry                time.Time
	wifi, charging, idle bool
}

func hashName(key string) string        { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }
func storeRoot(dir string) string       { return filepath.Join(dir, "PagehoundOffline") }
func (s *store) path(key string) string { return filepath.Join(s.root, s.Scope, hashName(key)) }
func (s *store) owns() bool             { return s != nil && disk.owners[s.root] == s }

// A decoder can ask on each playback tick without competing with disk writes.
func (s *store) claim() {
	if old := disk.owners[s.root]; old != nil {
		old.deadline.Store(0)
	}
	disk.owners[s.root] = s
	s.lastSeen.Store(s.Last)
	if !s.Locked {
		s.deadline.Store(s.Until)
	}
}
func (s *store) valid(now int64) bool {
	return s.owns() && !s.Locked && now >= s.Last-60 && now < s.Until
}
func (s *store) save() error {
	if !s.owns() {
		return locked
	}
	return s.writeManifest()
}

// Caller holds disk. Opening an existing library writes its updated lease
// before taking ownership so a failed open leaves the original session intact.
func (s *store) writeManifest() error {
	s.Last = max(s.Last, time.Now().Unix())
	s.lastSeen.Store(s.Last)
	data, err := json.Marshal(&s.manifest)
	if err != nil || len(data) > 64<<20 {
		return storageError
	}
	p := filepath.Join(s.root, "index")
	f, err := os.OpenFile(p+".new", os.O_WRONLY|os.O_TRUNC|os.O_CREATE, 0600)
	if err != nil {
		return storageError
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(p+".new", p) != nil {
		return storageError
	}
	_ = os.Remove(p + ".locked")
	return nil
}
func readStore(dir string) (*store, error) {
	if !filepath.IsAbs(dir) {
		return nil, storageError
	}
	s := &store{root: storeRoot(dir)}
	path := filepath.Join(s.root, "index")
	f, err := os.Open(path)
	quarantine := os.IsNotExist(err)
	if quarantine {
		f, err = os.Open(path + ".locked")
	}
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, storageError
	}
	defer f.Close()
	if json.NewDecoder(io.LimitReader(f, 64<<20)).Decode(&s.manifest) != nil || !hexDigest.MatchString(s.Scope) || s.Account != "" && !hexDigest.MatchString(s.Account) || s.Books == nil || s.Maps == nil || s.Skip == nil || s.Manual == nil || s.Pending == nil {
		return nil, storageError
	}
	s.identifyPlaces()
	if quarantine {
		s.Locked = true
	}
	return s, nil
}

// A same-directory rename needs no new file data. If the manifest can't be
// rewritten, retain it for recovery on a fresh, matching sign-in.
func (s *store) quarantine() {
	s.deadline.Store(0)
	s.Locked = true
	s.current = nil
	p := filepath.Join(s.root, "index")
	_ = os.Rename(p, p+".locked")
}
func (s *store) lock() {
	s.deadline.Store(0)
	s.Locked = true
	if s.save() != nil {
		s.quarantine()
	}
}
func (s *store) purge() error {
	if old := disk.owners[s.root]; old != nil {
		old.deadline.Store(0)
	}
	delete(disk.owners, s.root)
	s.Locked = true
	if os.RemoveAll(s.root) != nil {
		return storageError
	}
	return nil
}

// A confirmed sign-out is distinct from session expiry or normal process death.
func (c *Client) EraseDownloads() error {
	c.auth.Lock()
	defer c.auth.Unlock()
	if sessions := c.sessions; sessions != nil {
		sessions.mu.Lock()
		defer sessions.mu.Unlock()
		if sessions.owner == c && filepath.IsAbs(sessions.dir) {
			disk.Lock()
			err := removeHeld(storeRoot(sessions.dir), sessions.account)
			disk.Unlock()
			if err != nil {
				return err
			}
		}
	}
	disk.Lock()
	defer disk.Unlock()
	err := c.eraseWaves()
	for _, s := range []*store{c.recovery.Load(), c.cache.Load()} {
		if s.owns() {
			if failed := s.purge(); err == nil {
				err = failed
			}
			break
		}
	}
	return err
}
func (c *Client) lockDownloads() {
	disk.Lock()
	defer disk.Unlock()
	if s := c.cache.Load(); s.owns() {
		s.lock()
	}
	c.listRound.Add(1)
	if c.ownsWaves() {
		loseLibrary(c.waveRoot, c.sessionAccount, false)
	}
}
func (c *Client) Offline() bool { return c.local }
func (c *Client) AccessEnded() bool {
	now := time.Now().Unix()
	if c.leaseEnded(now) {
		return true
	}
	s := c.cache.Load()
	return s != nil && (now >= s.deadline.Load() || now < s.lastSeen.Load()-60)
}
func (c *Client) CanLeaveLibrary() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return !c.Closed() && !c.NeedsReload() && len(c.failedPlaces) == 0
}
func (c *Client) FailedPlace(id string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.failedPlaces[id]
}

func (c *Client) StoragePaused() bool { return c.recovery.Load() != nil }
func (c *Client) pauseStorage(s *store) {
	c.releaseWaves()
	if s.root != "" {
		s.quarantine()
		s.claim()
	}
	c.recovery.Store(s)
	c.cache.Store(nil)
}
func (c *Client) CheckAccess() error {
	disk.Lock()
	defer disk.Unlock()
	now := time.Now().Unix()
	if err := c.checkLease(now); err != nil {
		return err
	}
	s := c.cache.Load()
	if s == nil {
		return nil
	}
	if !s.valid(now) {
		if s.owns() && !s.Locked {
			s.lock()
		}
		return locked
	}
	if now > s.Last+60 {
		if err := s.save(); err != nil {
			if s.local {
				return err
			}
			c.pauseStorage(s)
		}
	}
	return nil
}
func (c *Client) HasDownloads() bool {
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	return s.valid(time.Now().Unix()) && !s.local && len(s.Books) != 0
}

func (c *Client) EnableDownloads(dir string) error {
	return c.enableDownloads(dir, true)
}

// The OS could not establish protection or backup exclusion. Still revoke
// other accounts and retain the real directory for recovery or sign-out.
func (c *Client) StorageUnavailable(dir string) error {
	return c.enableDownloads(dir, false)
}
func (c *Client) enableDownloads(dir string, prepared bool) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.Closed() || c.Offline() || c.stale.Load() {
		return denied
	}
	who := c.sessionInfo().identity
	account := who.scope(c.origin)
	c.mu.RLock()
	defer c.mu.RUnlock()
	scope := accountScope(account, c.shelf.PrivateLibrariesV1)
	if c.shelf.byID == nil {
		return denied
	}
	packed := packCatalog(&c.shelf, scope)
	// Sign-out takes the same lock before it removes the files.
	if sessions := c.sessions; sessions != nil {
		sessions.mu.Lock()
		defer sessions.mu.Unlock()
		if sessions.owner != c {
			return denied
		}
	}
	disk.Lock()
	defer disk.Unlock()
	if !filepath.IsAbs(dir) {
		return storageError
	}
	if c.AccessChanged() || c.Closed() {
		return denied
	}
	root := storeRoot(dir)
	c.attachWaves(root)
	c.sessionAccount = account
	previous := disk.owners[root]
	// A list that this catalog can't replace is out of date.
	begun := false
	defer func() {
		if !begun {
			loseLibrary(root, account, false)
		}
	}()
	if sweepWaves(root, account) != nil {
		return storageError
	}
	s, err := readStore(dir)
	if err != nil {
		// Nobody can tell whose these are.
		if os.RemoveAll(filepath.Join(root, "waveforms")) != nil {
			return storageError
		}
		return c.pauseLoginStorage(&store{root: root})
	}
	c.recovery.Store(nil)
	if prepared || s.account() != account {
		if err := s.moveWaves(account); err != nil {
			return err
		}
	}
	if !c.shelf.Download || s.account() != account {
		if s.holdPlaces() != nil || s.purge() != nil {
			return c.pauseLoginStorage(s)
		}
		if !c.shelf.Download {
			if prepared {
				c.claimWaves(root, account)
				begun = true
				lease := c.beginLibrary(&c.shelf, packed)
				c.reconcileWaves(&c.shelf)
				c.reconcileThumbs(packed.covers)
				c.finishLibrary(lease)
			}
			return nil
		}
		s.manifest = manifest{Account: account, Scope: scope, Settings: policy{EPUB: true, Timing: true}, Books: map[string]savedBook{}, Maps: map[string]savedMap{}, Pending: map[string]localPlace{}, Skip: map[string]bool{}, Manual: map[string]bool{}}
		if s.reclaimPlaces() != nil {
			return c.pauseLoginStorage(s)
		}
	} else if s.Scope != scope {
		// The same reader upgraded. Only carry files forward through the
		// verified catalog below. A crash in the middle leaves a locked index.
		s.quarantine()
		oldPath, newPath := filepath.Join(s.root, s.Scope), filepath.Join(s.root, scope)
		if _, err := os.Stat(newPath); err != nil && os.Rename(oldPath, newPath) != nil {
			return c.pauseLoginStorage(s)
		}
		s.Scope = scope
		_ = os.RemoveAll(s.artDir())
	}
	s.Account = account
	s.PrivateLibrariesV1 = c.shelf.PrivateLibrariesV1
	if !prepared || os.MkdirAll(filepath.Join(s.root, s.Scope), 0700) != nil {
		return c.pauseLoginStorage(s)
	}
	s.renew(c.shelf.taken)
	s.claim()
	c.cache.Store(s)
	c.claimWaves(root, account)
	begun = true
	lease := c.beginLibrary(&c.shelf, packed)
	if err = s.refresh(&c.shelf); err != nil {
		return c.pauseLoginStorage(s)
	}
	if previous != nil && previous.local {
		s.continueOffline(&c.shelf)
	}
	c.reconcileWaves(&c.shelf)
	c.reconcileThumbs(packed.covers)
	c.finishLibrary(lease)
	_ = os.Remove(s.pendingFile())
	return nil
}
func (c *Client) pauseLoginStorage(s *store) error {
	c.pauseStorage(s)
	// Never finish switching accounts with a still-open manifest.
	if _, err := os.Stat(filepath.Join(s.root, "index")); !os.IsNotExist(err) {
		return storageError
	}
	return nil
}

// Dated from the catalog, not from when it was saved.
func (s *store) renew(taken int64) {
	s.Last = time.Now().Unix()
	s.Until = leaseEnd(taken)
	s.Locked = false
}

func (c *Client) refreshDownloads(lib *library) error {
	disk.Lock()
	defer disk.Unlock()
	c.reconcileStore(lib, false)
	return nil
}

// Save a complete catalog, with mu held until it is also installed. False
// means that access was revoked after the walk began.
func (c *Client) commitCatalog(lib *library, p packed, round int64) bool {
	disk.Lock()
	defer disk.Unlock()
	if c.accessRound.Load() != round {
		return false
	}
	if c.waveRoot == "" {
		return true // not on this device yet, see enableDownloads
	}
	c.listRound.Add(1)
	lease := c.beginLibrary(lib, p)
	if !c.reconcileStore(lib, true) {
		lease = nil
	}
	// Streaming accounts have waveforms too, without a store.
	c.reconcileWaves(lib)
	c.reconcileThumbs(p.covers)
	c.finishLibrary(lease)
	return true
}

// Needs disk held. False means the index and the catalog may disagree.
func (c *Client) reconcileStore(lib *library, completeCatalog bool) bool {
	s := c.cache.Load()
	if !s.owns() || s.local {
		return c.recovery.Load() == nil
	}
	if !lib.Download {
		c.cache.Store(nil)
		if s.holdPlaces() != nil || s.purge() != nil {
			c.pauseStorage(s)
			return false
		}
		return true
	}
	// A late job response can update a map, never renew a revoked lease.
	if completeCatalog {
		s.renew(lib.taken)
		s.deadline.Store(s.Until)
	}
	if s.refresh(lib) != nil {
		c.pauseStorage(s)
		return false
	}
	return true
}
func snapshot(b edition, mate *edition, size int64) savedBook {
	// Retain only the data needed to browse, render, validate and resume this edition.
	row := edition{ProgressActionsV1: b.ProgressActionsV1, ID: b.ID, Library: b.Library, Visibility: b.Visibility, AudienceRevision: b.AudienceRevision, Generation: b.Generation, Title: b.Title, Author: b.Author, Kind: b.Kind, Pair: b.Pair, Tracks: b.Tracks, Chapters: b.Chapters, TextProfile: b.TextProfile, MapID: b.MapID, Place: b.Place, PairRevision: b.PairRevision, FollowRevision: b.FollowRevision, Follow: b.Follow, Series: b.Series, Number: b.Number,
		MigrationHeld: b.MigrationHeld, ListeningHeld: b.ListeningHeld || len(b.Held) > 0,
		SeriesList: b.SeriesList, Contributors: b.Contributors, Genres: b.Genres,
		Description: b.Description, Narrators: b.Narrators, Copies: b.Copies}
	saved := savedBook{Book: row, Size: size}
	if mate != nil {
		saved.OtherGeneration = mate.Generation
		saved.OtherAudienceRevision = mate.AudienceRevision
		saved.OtherBase = mate.Place.Revision
	}
	return saved
}
func (m savedMap) matches(e, a *edition) bool {
	return e != nil && a != nil && m.ID != "" && e.Pair == a.ID && a.Pair == e.ID && e.MapID == m.ID && a.MapID == m.ID && m.Audio == a.ID && m.EbookGeneration == e.Generation && m.AudioGeneration == a.Generation
}
func (s *store) refresh(lib *library) error {
	s.current = nil
	s.identifyPlaces()
	for id, old := range s.Books {
		b := lib.find(id)
		if b == nil || b.Generation != old.Book.Generation || !slices.Equal(b.Tracks, old.Book.Tracks) || !s.complete(*b) {
			delete(s.deferred, id)
			delete(s.Books, id)
			continue
		}
		mate := lib.find(b.Pair)
		if pending, ok := s.Pending[id]; ok && (pending.pairChanged(*b, mate) || pending.audienceChanged(*b, mate)) {
			delete(s.deferred, id)
		}
		next := snapshot(*b, mate, old.Size)
		if b.AudienceRevision != old.Book.AudienceRevision || b.Library != old.Book.Library || b.Pair != old.Book.Pair ||
			next.OtherGeneration != old.OtherGeneration || next.OtherAudienceRevision != old.OtherAudienceRevision {
			if err := os.Remove(filepath.Join(s.path(id), "cover")); err != nil && !os.IsNotExist(err) {
				return storageError
			}
		}
		s.Books[id] = next
	}
	for id, m := range s.Maps {
		e, a := s.Books[id].Book, s.Books[m.Audio].Book
		if !m.matches(&e, &a) {
			delete(s.Maps, id)
		}
	}
	for _, set := range []map[string]bool{s.Skip, s.Manual} {
		for key := range set {
			if lib.find(strings.TrimPrefix(key, timingPrefix)) == nil {
				delete(set, key)
			}
		}
	}
	for key := range s.Manual {
		if id, isMap := strings.CutPrefix(key, timingPrefix); isMap {
			b := lib.find(id)
			if b == nil || !s.timingReady(*b) || s.Maps[id].ID != "" {
				delete(s.Manual, key)
			}
		} else if s.Books[key].Book.ID != "" {
			delete(s.Manual, key)
		}
	}
	// Keep resumable staging directories only for the current edition identity.
	keep := map[string]bool{}
	for id := range s.Books {
		keep[hashName(id)] = true
	}
	for id := range s.Maps {
		keep[hashName(timingPrefix+id)] = true
	}
	for i := range lib.Items {
		b := &lib.Items[i]
		if _, ok := s.Books[b.ID]; !ok && (s.Manual[b.ID] || s.automatic(b.Kind) && !s.Skip[b.ID]) {
			keep[hashName(stageKey(*b))] = true
		}
	}
	folder := filepath.Join(s.root, s.Scope)
	list, err := os.ReadDir(folder)
	if err != nil {
		return storageError
	}
	for _, entry := range list {
		if !keep[entry.Name()] && os.RemoveAll(filepath.Join(folder, entry.Name())) != nil {
			return storageError
		}
	}
	if lib.PrivateLibrariesV1 {
		if err := s.reconcilePictures(lib); err != nil {
			return err
		}
	}
	return s.save()
}
func (s *store) complete(b edition) bool {
	if len(b.Tracks) == 0 || !keyPattern.MatchString(b.ID) {
		return false
	}
	for i, t := range b.Tracks {
		st, err := os.Stat(trackPath(s.path(b.ID), i))
		if err != nil || !st.Mode().IsRegular() || st.Size() != t.Bytes {
			return false
		}
	}
	return true
}

// MaySkipRemovalPrompt must fail closed. A damaged or inaccessible index
// cannot prove there are no saved books or unsynced reading places.
func MaySkipRemovalPrompt(dir string) bool {
	disk.Lock()
	defer disk.Unlock()
	s, err := readStore(dir)
	if err != nil {
		return false
	}
	if s.Scope == "" {
		_, err = os.Stat(s.root)
		return os.IsNotExist(err)
	}
	return !s.Locked && len(s.Books) == 0 && len(s.Pending) == 0
}

func SavedCount(dir string) int {
	disk.Lock()
	defer disk.Unlock()
	s, err := readStore(dir)
	if err != nil {
		return 0
	}
	return len(s.Books)
}
func UnsyncedCount(dir string) int {
	disk.Lock()
	defer disk.Unlock()
	s, err := readStore(dir)
	if err != nil {
		return 0
	}
	return len(s.Pending)
}
func (c *Client) localRange(b edition, index int, start, size int64) ([]byte, error) {
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if s == nil {
		return nil, nil
	}
	if !s.valid(time.Now().Unix()) {
		return nil, locked
	}
	if saved, ok := s.Books[b.ID]; ok && saved.Book.Generation == b.Generation {
		f, err := os.Open(trackPath(s.path(b.ID), index))
		if err == nil {
			defer f.Close()
			buf := make([]byte, size)
			if _, err = f.ReadAt(buf, start); err == nil {
				return buf, nil
			}
		}
		if s.local {
			return nil, storageError
		}
	}
	if s.local {
		return nil, onlineOnly
	}
	return nil, nil
}
func (c *Client) localMap(e, a edition) (cueMap, bool) {
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	var m cueMap
	if !s.valid(time.Now().Unix()) || !s.Maps[e.ID].matches(&e, &a) {
		return m, false
	}
	data, err := os.ReadFile(s.path(timingPrefix + e.ID))
	return m, err == nil && len(data) <= 32<<20 && json.Unmarshal(data, &m) == nil && m.valid(e, a)
}

func (c *Client) savedCover(id string) ([]byte, error) {
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.valid(time.Now().Unix()) || s.Books[id].Book.ID == "" {
		return nil, missing
	}
	data, err := os.ReadFile(filepath.Join(s.path(id), "cover"))
	if err != nil || len(data) > 8<<20 {
		return nil, missing
	}
	return data, nil
}
