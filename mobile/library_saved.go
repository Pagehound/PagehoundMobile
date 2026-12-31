package mobile

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The last complete catalog, so the whole library is there after a restart
// without a connection. It lives in the account's folder beside the store
// (waveform.go), which has one owner and goes at sign-out or a switch.
//
// The list decides which books exist offline. It changes together with its
// lease and the download index, in an order where a crash can only lock
// offline access, never show a withdrawn book.
const libraryFormat = 1

var libraryUnpacked int64 = 256 << 20

type savedLibrary struct {
	Format  int
	Scope   string
	Taken   int64 // when the server sent this catalog
	Library library
}

// Kept apart from the list because it changes every minute offline.
type libraryLease struct {
	Scope       string
	Until, Last int64
	Locked      bool
	// What this account could see, to notice a loss on the first page of a
	// catalog even if the rest never arrives.
	Download  bool
	Libraries []destination
}

var connectFirst = errors.New("Connect to Pagehound to read or listen to this book.")

func listFile(folder string) string  { return filepath.Join(folder, "library") }
func leaseFile(folder string) string { return filepath.Join(folder, "lease") }

func accountScope(account string, private bool) string {
	if private {
		return hashName(account + "/privateLibrariesV1")
	}
	return account
}

// Dated from the catalog, not from when it was saved.
func leaseEnd(taken int64) int64 {
	if taken == 0 {
		taken = time.Now().Unix()
	}
	return taken + leaseSeconds
}

// Everything that takes long, prepared before any lock is taken.
type packed struct {
	scope  string
	data   []byte // nil if it can't be saved
	covers map[string]bool
}

func packLibrary(lib *library, scope string) packed {
	var out bytes.Buffer
	z, _ := gzip.NewWriterLevel(&out, gzip.BestSpeed)
	p := packed{scope: scope}
	if json.NewEncoder(z).Encode(savedLibrary{libraryFormat, scope, lib.taken, *lib}) == nil && z.Close() == nil {
		p.data = out.Bytes()
	}
	return p
}

// A complete catalog also decides which covers stay.
func packCatalog(lib *library, scope string) packed {
	p := packLibrary(lib, scope)
	p.covers = coverKeys(lib, scope)
	return p
}

// Every function below needs disk held.

func replaceFile(path string, data []byte) error {
	f, err := os.OpenFile(path+".new", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err == nil {
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
		if closed := f.Close(); err == nil {
			err = closed
		}
		if err == nil {
			err = os.Rename(path+".new", path)
		}
	}
	if err != nil {
		os.Remove(path + ".new")
		return storageError
	}
	return nil
}

func readLease(folder string) *libraryLease {
	data, err := os.ReadFile(leaseFile(folder))
	if os.IsNotExist(err) {
		return nil
	}
	var l libraryLease
	if err != nil || json.Unmarshal(data, &l) != nil || !hexDigest.MatchString(l.Scope) {
		return &libraryLease{Locked: true}
	}
	return &l
}
func (l *libraryLease) save(folder string) error {
	return replaceFile(leaseFile(folder), []byte(encode(l)))
}
func (l *libraryLease) valid(now int64) bool {
	return !l.Locked && now >= l.Last-60 && now < l.Until
}

// A list is never opened without its lease, so removing the lease also locks.
func lockLease(folder string) {
	l := readLease(folder)
	if l == nil {
		if _, err := os.Stat(folder); err != nil {
			return
		}
		l = &libraryLease{}
	}
	l.Locked, l.Download, l.Libraries = true, false, nil
	if l.save(folder) != nil {
		os.Remove(leaseFile(folder))
	}
}

func removeList(folder string) bool {
	os.Remove(listFile(folder) + ".new")
	err := os.Remove(listFile(folder))
	return err == nil || os.IsNotExist(err)
}

func readList(folder, scope string) *savedLibrary {
	f, err := os.Open(listFile(folder))
	if err != nil {
		return nil
	}
	defer f.Close()
	var saved savedLibrary
	z, err := gzip.NewReader(f)
	if err == nil {
		limited := &io.LimitedReader{R: z, N: libraryUnpacked}
		err = json.NewDecoder(limited).Decode(&saved)
		if err == nil {
			// Read to the end, so a cut-off file fails its checksum.
			_, err = io.Copy(io.Discard, limited)
		}
		if limited.N == 0 {
			err = invalid
		}
	}
	if err != nil || saved.Format != libraryFormat || saved.Scope != scope {
		removeList(folder)
		return nil
	}
	return &saved
}

// For a login that hasn't attached its storage. The downloads can be older
// than the saved list, so lock them on their own too.
func loseSaved(dir, account string, rejected bool) {
	if !filepath.IsAbs(dir) {
		return
	}
	if s, err := readStore(dir); err == nil && s.account() == account {
		// Places reached offline still continue in what remains.
		old := disk.owners[s.root]
		s.local = old != nil && old.local
		s.claim()
		s.lock()
	}
	loseLibrary(storeRoot(dir), account, rejected)
}

// Access is gone for certain. Whoever has the library open, close it.
func loseLibrary(root, account string, rejected bool) {
	folder := waveFolder(root, account)
	lockLease(folder)
	removeList(folder)
	if o := disk.waves[root]; o != nil && o.local && o.waveDir == folder {
		if rejected {
			o.refused.Store(true)
		}
		o.leaseUntil.Store(0)
	}
}

// The first half of a commit. From here an offline start says "connect
// first" until finishLibrary has everything in agreement.
func (c *Client) beginLibrary(lib *library, p packed) *libraryLease {
	if !c.ownsWaves() {
		// Storage paused after this login attached. An old list must not
		// outlive the catalog that replaces it.
		if c.waveRoot != "" && c.waveLogin == disk.logins[c.waveRoot] {
			loseLibrary(c.waveRoot, c.sessionAccount, false)
		}
		return nil
	}
	if err := os.Mkdir(c.waveDir, 0700); err != nil && !os.IsExist(err) {
		return nil
	}
	c.listScope = p.scope
	grants := slices.Clone(lib.Libraries)
	for i := range grants {
		grants[i].Name = ""
	}
	l := &libraryLease{Scope: p.scope, Until: leaseEnd(lib.taken), Last: time.Now().Unix(), Locked: true,
		Download: lib.Download, Libraries: grants}
	if l.save(c.waveDir) != nil {
		// Without a lease the index stands alone. Set the old one aside until
		// refresh writes one that agrees with this catalog.
		if s := c.cache.Load(); s.owns() {
			index := filepath.Join(s.root, "index")
			_ = os.Rename(index, index+".locked")
		}
		removeList(c.waveDir)
		os.Remove(leaseFile(c.waveDir))
		return nil
	}
	// This is small and always needed, so it may use the reserve.
	saved := p.data != nil && replaceFile(listFile(c.waveDir), p.data) == nil
	if !saved && !removeList(c.waveDir) {
		return nil
	}
	c.listDirty.Store(0)
	return l
}
func (c *Client) finishLibrary(l *libraryLease) {
	if l != nil {
		l.Locked = false
		_ = l.save(c.waveDir) // on failure it stays locked
	}
}

// The reader's own confirmed changes. Call with mu held for writing.
func (c *Client) touched() { c.listDirty.CompareAndSwap(0, time.Now().Unix()) }

// SaveLibrary keeps the reader's latest changes when the app leaves the
// foreground. Call it off the UI thread.
func (c *Client) SaveLibrary() {
	c.listing.Lock()
	defer c.listing.Unlock()
	c.saveShelf()
}

// Called by the background work of an open app. A very large library waits
// longer between saves.
func (c *Client) saveSoon() {
	since := c.listDirty.Load()
	if since == 0 || time.Now().Unix()-since < max(60, c.listCost.Load()) || !c.listing.TryLock() {
		return
	}
	defer c.listing.Unlock()
	start := time.Now()
	c.saveShelf()
	c.listCost.Store(int64(time.Since(start).Seconds() * 100))
}

// Caller holds listing, so an older copy can't replace a newer one.
func (c *Client) saveShelf() {
	if c.local {
		return
	}
	round := c.listRound.Load()
	since := c.listDirty.Swap(0)
	if since == 0 {
		return
	}
	saved := false
	defer func() {
		if !saved {
			c.listDirty.CompareAndSwap(0, since)
		}
	}()
	c.mu.RLock()
	lib := c.shelf
	lib.Items = slices.Clone(lib.Items)
	lib.Collections = slices.Clone(lib.Collections)
	c.mu.RUnlock()
	disk.Lock()
	scope := accountScope(c.sessionAccount, lib.PrivateLibrariesV1)
	usable := c.ownsWaves() && lib.byID != nil
	disk.Unlock()
	if !usable {
		return
	}
	data := packLibrary(&lib, scope).data
	disk.Lock()
	defer disk.Unlock()
	if data == nil || !c.ownsWaves() || c.Closed() || c.AccessChanged() || c.stale.Load() || c.listRound.Load() != round {
		return
	}
	l := readLease(c.waveDir)
	saved = l != nil && !l.Locked && l.Scope == scope &&
		replaceFile(listFile(c.waveDir), data) == nil
}

// At most one account has a folder. A streaming account has nothing else
// that names it.
func savedAccount(root string) string {
	found, _ := filepath.Glob(waveFolder(root, "*"))
	if len(found) != 1 {
		return ""
	}
	account := strings.TrimPrefix(found[0], waveFolder(root, ""))
	if !hexDigest.MatchString(account) {
		return ""
	}
	return account
}

type savedState struct {
	store   *store
	account string
	lease   *libraryLease
}

// What an offline start may use. The lease and an index are set together, so
// both must be valid. Without a lease there was never a list.
func readSaved(dir string) (savedState, error) {
	s, err := readStore(dir)
	if err != nil {
		return savedState{}, err
	}
	v := savedState{store: s, account: savedAccount(s.root)}
	if s.Scope != "" {
		v.account = s.account()
	}
	if v.account != "" {
		v.lease = readLease(waveFolder(s.root, v.account))
	}
	return v, nil
}
func (v savedState) open(now int64) bool {
	s := v.store
	if v.lease != nil && (!v.lease.valid(now) || s.Scope != "" && s.Scope != v.lease.Scope) {
		return false
	}
	return s.Scope == "" || !s.Locked && now >= s.Last-60 && now < s.Until
}

// CanOpenSaved is available before login. It names no server or account.
func CanOpenSaved(dir string) bool {
	disk.Lock()
	defer disk.Unlock()
	v, err := readSaved(dir)
	if err != nil || !v.open(time.Now().Unix()) {
		return false
	}
	if v.lease != nil {
		if _, err := os.Stat(listFile(waveFolder(v.store.root, v.account))); err == nil {
			return true
		}
	}
	return len(v.store.Books) > 0
}

// OpenSaved shows the library as of the last sync, or only the downloads if
// no list was ever saved.
func OpenSaved(dir string) (*Client, error) {
	disk.Lock()
	defer disk.Unlock()
	v, err := readSaved(dir)
	if err != nil {
		return nil, err
	}
	s, now := v.store, time.Now().Unix()
	folder := waveFolder(s.root, v.account)
	if !v.open(now) {
		if v.lease != nil && !v.lease.Locked {
			lockLease(folder)
		}
		if s.Scope != "" && !s.Locked {
			s.claim()
			s.lock()
		}
		return nil, locked
	}
	var list *savedLibrary
	if v.lease != nil {
		list = readList(folder, v.lease.Scope)
	}
	lib := library{PrivateLibrariesV1: s.PrivateLibrariesV1, Download: true, Username: "Downloads"}
	if list != nil {
		lib = list.offline()
		for i := range lib.Items {
			if b := &lib.Items[i]; b.Kind != "" {
				s.overlay(b)
			}
		}
	} else {
		for id, done := range s.Books {
			if b := done.Book; b.ID == id && s.complete(b) {
				b.Stored = true
				lib.Items = append(lib.Items, b)
			}
		}
	}
	if len(lib.Items) == 0 && list == nil {
		return nil, errors.New("No complete downloads on this device.")
	}
	lib.byID = map[string]int{}
	for i := range lib.Items {
		b := &lib.Items[i]
		b.Timeline = 1
		lib.byID[b.ID] = i
	}
	for id, move := range s.Pending {
		if b := lib.find(id); b != nil && b.Stored && move.Progress == nil && move.matches(b) {
			b.Place = move.Device
		}
	}
	for i := range lib.Items {
		b := &lib.Items[i]
		mate := lib.find(b.Pair)
		if mate == nil {
			if b.Pair != "" {
				b.ProgressActionsV1 = false
			}
			b.Pair, b.MapID = "", ""
		} else if !b.Stored || !mate.Stored {
			b.ProgressActionsV1, b.MapID = false, ""
		}
		if !b.Stored {
			b.ProgressActionsV1 = false
		}
		e := b
		if b.Kind == "audio" {
			e = mate
		}
		if e == nil || !s.Maps[e.ID].matches(e, lib.find(e.Pair)) {
			b.MapID = ""
		}
	}
	s.projectProgress(&lib)
	lib.selectRecordings()
	lib.RecordingIDs = slices.DeleteFunc(lib.RecordingIDs, func(id string) bool { return !lib.find(id).Stored })
	c := newClient("", nil)
	c.local, c.shelf, c.timeline = true, lib, 1
	if s.Scope != "" {
		s.local = true
		if err = s.writeManifest(); err != nil {
			return nil, err
		}
		s.claim()
		c.cache.Store(s)
	}
	if v.lease != nil {
		c.leased = true
		c.leaseUntil.Store(v.lease.Until)
		c.leaseSeen.Store(v.lease.Last)
	}
	// Never clean up here. Only a complete catalog knows what is gone.
	if v.account != "" {
		c.attachWaves(s.root)
		if s.Scope != "" {
			_ = s.moveWaves(v.account) // always its own
		}
		c.claimWaves(s.root, v.account)
		if v.lease != nil {
			c.listScope = v.lease.Scope
		}
	}
	return c, nil
}

// Offline nothing can be changed on the server, so nothing offers it.
func (saved *savedLibrary) offline() library {
	from := saved.Library
	lib := library{PrivateLibrariesV1: from.PrivateLibrariesV1, Download: from.Download, Username: from.Username,
		Libraries: from.Libraries, Collections: from.Collections, Items: from.Items, taken: saved.Taken}
	for i := range lib.Items {
		b := &lib.Items[i]
		// These two flags block unsafe progress actions, so they stay.
		b.ListeningHeld = b.ListeningHeld || len(b.Held) > 0
		b.Held, b.Previous, b.Removed, b.Analysis, b.SharingActions = nil, nil, nil, nil, nil
		b.Stored, b.Tied = false, false
	}
	return lib
}

// The index is newer for what it owns. Everything else, like the rating or
// tags, only the list has.
func (s *store) overlay(b *edition) {
	done, ok := s.Books[b.ID]
	d := done.Book
	if !ok || d.Generation != b.Generation || !s.complete(d) {
		return
	}
	b.Stored = true
	if d.Place.Revision >= b.Place.Revision {
		b.Place = d.Place
	}
	if d.Pair == b.Pair {
		b.PairRevision, b.FollowRevision, b.Follow = d.PairRevision, d.FollowRevision, d.Follow
		b.MapID, b.TextProfile, b.ProgressActionsV1 = d.MapID, d.TextProfile, d.ProgressActionsV1
	} else {
		b.ProgressActionsV1 = false
	}
	b.MigrationHeld, b.ListeningHeld = d.MigrationHeld, d.ListeningHeld
}

func (c *Client) leaseEnded(now int64) bool {
	until := c.leaseUntil.Load()
	return c.leased && (now >= until || now < c.leaseSeen.Load()-60)
}

// Like the store's own check, once a minute. Needs disk held.
func (c *Client) checkLease(now int64) error {
	if !c.leased {
		return nil
	}
	if c.leaseEnded(now) {
		if c.ownsWaves() {
			lockLease(c.waveDir)
		}
		c.leaseUntil.Store(0)
		return locked
	}
	if now > c.leaseSeen.Load()+60 && c.ownsWaves() {
		l := readLease(c.waveDir)
		if l == nil || l.Locked {
			c.leaseUntil.Store(0)
			return locked
		}
		l.Last = now
		if l.save(c.waveDir) != nil {
			return storageError
		}
		c.leaseSeen.Store(now)
	}
	return nil
}

// SavedAt is when the server sent the list, in seconds, or 0 without a list.
func (c *Client) SavedAt() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.local {
		return 0
	}
	return c.shelf.taken
}

// SessionEnded means the server refused the saved sign-in while the offline
// library was open. Reconnecting can't help then, only signing in.
func (c *Client) SessionEnded() bool { return c.refused.Load() }

// ContinuesOffline means that View shows places from this device over the ones
// OpenLibrary returned.
func (c *Client) ContinuesOffline() bool {
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	return s.owns() && len(s.deferred) > 0
}

// Places reached on this device and not yet reviewed. Lay them over the
// confirmed shelf before showing or grouping it. Needs mu for reading.
func (c *Client) displayed() library {
	view := c.shelf
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.owns() || len(s.deferred) == 0 {
		return view
	}
	view.Items = slices.Clone(view.Items)
	for key := range s.deferred {
		pending, ok := s.Pending[key]
		row := view.find(key)
		if !ok || row == nil {
			continue
		}
		row.Place = pending.Device
		row.Tied = false
		if mate := view.find(row.Pair); mate != nil {
			mate.Tied = false
		}
	}
	return view
}

// Listening or reading offline goes on after the connection returns. This is
// the rule for an interrupted stream: show and continue from this device,
// and keep one review with the original bases.
func (s *store) continueOffline(lib *library) {
	for id, p := range s.Pending {
		b := lib.find(id)
		if b == nil || p.Progress != nil || !p.matches(b) {
			continue
		}
		if mate := lib.find(b.Pair); p.pairChanged(*b, mate) || p.audienceChanged(*b, mate) {
			continue
		}
		if s.deferred == nil {
			s.deferred = map[string]bool{}
		}
		s.deferred[id] = true
	}
}
