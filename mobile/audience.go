package mobile

import (
	"net/url"
	"path/filepath"
	"slices"
)

type destination struct{ ID, Name, Visibility string }
type uploadOptions struct {
	Enabled, DefaultPrivate bool
	UsedBytes               int64
	QuotaBytes              *int64
	Destinations            []destination
}

func (o *uploadOptions) valid() bool {
	if o == nil {
		return true
	}
	seen := map[string]bool{}
	private := false
	for _, d := range o.Destinations {
		if d.ID == "" || d.Name == "" || seen[d.ID] {
			return false
		}
		seen[d.ID] = true
		switch d.Visibility {
		case "shared":
		case "private":
			if private || !o.Enabled {
				return false
			}
			private = true
		default:
			return false
		}
	}
	return true
}

func (o *uploadOptions) equal(other *uploadOptions) bool {
	if o == nil || other == nil {
		return o == other
	}
	return o.Enabled == other.Enabled && o.DefaultPrivate == other.DefaultPrivate && slices.Equal(o.Destinations, other.Destinations)
}

func (o *uploadOptions) find(id string) destination {
	if o != nil {
		for _, d := range o.Destinations {
			if d.ID == id {
				return d
			}
		}
	}
	return destination{}
}

func (b *edition) normalizeAudience(capable bool) bool {
	if b.LibraryID != "" {
		b.Library = b.LibraryID
	}
	if !capable {
		if b.Visibility != "" && b.Visibility != "shared" {
			return false
		}
		b.Visibility = "shared"
		b.SharingActions = nil
		return true
	}
	return b.Library != "" && (b.Visibility == "shared" || b.Visibility == "private")
}

func (b edition) inScope(branch, scope string) bool {
	return (branch == "" || b.Library == branch) &&
		(scope == "" || scope == "shared" && b.Visibility != "private" || scope == "private" && b.Visibility == "private")
}

// Projection is only for browsing. The original, reciprocal pair, individual
// file references and all write bases stay intact in the authorized catalog.
func (s *library) project(branch, scope string) (*library, map[string]string) {
	if branch == "" && scope == "" && !s.PrivateLibrariesV1 {
		return s, nil
	}
	p := &library{byID: map[string]int{}}
	references := map[string]string{}
	chosen := map[[2]string]int{}
	for _, b := range s.Items {
		if !b.inScope(branch, scope) {
			continue
		}
		if mate := s.find(b.Pair); mate == nil || !mate.inScope(branch, scope) {
			b.Pair = ""
		}
		key := [2]string{b.Kind, b.Generation}
		// Only collapse exact, authorized references in All books. Prefer
		// an actual pair, then a reader's private copy, never rebase a place.
		if scope == "" && branch == "" && b.Generation != "" {
			if index, ok := chosen[key]; ok {
				old := p.Items[index]
				if b.Stored != old.Stored {
					// Offline only a downloaded copy can be opened.
					if b.Stored {
						p.Items[index] = b
					}
				} else if old.Pair == "" && b.Pair != "" || (old.Pair == "") == (b.Pair == "") && old.Visibility != "private" && b.Visibility == "private" {
					p.Items[index] = b
				}
				continue
			}
			chosen[key] = len(p.Items)
		}
		p.Items = append(p.Items, b)
	}
	for i, b := range p.Items {
		p.byID[b.ID] = i
	}
	for i, b := range p.Items {
		if mate := p.find(b.Pair); mate == nil || mate.Pair != b.ID {
			p.Items[i].Pair = ""
		}
	}
	for _, b := range s.Items {
		if i, ok := chosen[[2]string{b.Kind, b.Generation}]; ok {
			references[b.ID] = p.Items[i].ID
		}
	}
	for _, v := range s.Collections {
		if scope == "private" && v.Shared {
			continue
		}
		var members []string
		for _, id := range v.Items {
			if key, ok := references[id]; ok {
				id = key
			}
			if p.find(id) != nil {
				members = append(members, id)
			}
		}
		if len(members) == 0 && (branch != "" || scope != "") {
			continue
		}
		v.Items = members
		p.Collections = append(p.Collections, v)
	}
	return p, references
}

// A 410 can represent a grant change halfway through a paged read. Keep
// offline files locked until a complete, verified catalog replaces it.
func (c *Client) revokeAccess() {
	c.accessRound.Add(1)
	c.listRound.Add(1)
	if !c.revoked.Swap(true) {
		c.stale.Store(true)
		c.lockDownloads()
		// An interrupted cold restore has not attached its downloads yet.
		// Fence the matching stored lease before showing recovery choices.
		if c.cache.Load() == nil {
			c.auth.Lock()
			defer c.auth.Unlock()
			if sessions := c.sessions; sessions != nil {
				sessions.mu.Lock()
				defer sessions.mu.Unlock()
				if sessions.owner == c {
					disk.Lock()
					defer disk.Unlock()
					account := c.login.identity.scope(c.origin)
					if s, err := readStore(sessions.dir); err == nil && s.account() == account {
						s.claim()
						s.lock()
					}
					if filepath.IsAbs(sessions.dir) {
						loseLibrary(storeRoot(sessions.dir), account, false)
					}
				}
			}
		}
	}
}
func (c *Client) AccessChanged() bool { return c.revoked.Load() }

// The grants on each page are complete even when its list of books isn't.
// Don't wait for another network request to lock a revoked download. A cold
// restore has no installed shelf, so compare the saved library IDs as well.
func (c *Client) fenceCatalogPage(page *library, removed []string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.Closed() || c.AccessChanged() {
		return
	}
	s := &c.shelf
	if s.PrivateLibrariesV1 && s.lostAccess(page) || !page.Download && (s.Download || s.byID == nil && c.savedDownload()) {
		c.revokeAccess()
		return
	}
	for _, id := range removed {
		if s.find(id) != nil {
			c.revokeAccess()
			return
		}
	}
	if s.byID == nil && page.PrivateLibrariesV1 && c.savedGrantLost(page) {
		c.revokeAccess()
	}
}

// A streaming account that was streaming before has lost nothing.
func (c *Client) savedDownload() (had bool) {
	c.savedGrants(func(s *store, l *libraryLease) { had = s != nil || l != nil && l.Download })
	return had
}
func (c *Client) savedGrantLost(page *library) (lost bool) {
	missing := func(id, visibility string) bool {
		return !slices.ContainsFunc(page.Libraries, func(d destination) bool { return d.ID == id && d.Visibility == visibility })
	}
	c.savedGrants(func(s *store, l *libraryLease) {
		if l != nil {
			lost = slices.ContainsFunc(l.Libraries, func(d destination) bool { return missing(d.ID, d.Visibility) })
		}
		if s != nil && !s.Locked {
			for _, saved := range s.Books {
				b := saved.Book
				lost = lost || b.Library != "" && missing(b.Library, b.Visibility)
			}
		}
	})
	return lost
}

// What a cold login left on this device.
func (c *Client) savedGrants(use func(*store, *libraryLease)) {
	c.auth.Lock()
	defer c.auth.Unlock()
	sessions := c.sessions
	if sessions == nil {
		return
	}
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	if sessions.owner != c || !filepath.IsAbs(sessions.dir) {
		return
	}
	account := c.login.identity.scope(c.origin)
	disk.Lock()
	defer disk.Unlock()
	s, err := readStore(sessions.dir)
	if err != nil || s.account() != account {
		s = nil
	}
	use(s, readLease(waveFolder(storeRoot(sessions.dir), account)))
}

// Use the same references for All books and the car. Scoped lists keep
// individual references and the playhead belonging to each one.
func (s *library) selectRecordings() {
	projected, _ := s.project("", "")
	s.RecordingIDs = []string{}
	for i := range projected.Items {
		if b := &projected.Items[i]; b.Kind == "audio" {
			s.RecordingIDs = append(s.RecordingIDs, b.ID)
		}
	}
}

// Compare grants by ID. Renames, new grants, reordered destinations and
// changes to the preferred upload destination do not remove any rights.
func (s *library) lostAccess(next *library) bool {
	if !next.PrivateLibrariesV1 || next.UploadOptions == nil || !next.UploadOptions.valid() ||
		s.Download && !next.Download || s.Manage && !next.Manage || s.Analyze && !next.Analyze ||
		s.Metadata && !next.Metadata || s.Admin && !next.Admin || s.Invite && !next.Invite ||
		s.Upload && !next.Upload || s.Convert && !next.Convert || s.Install && !next.Install ||
		s.NativeManage && !next.NativeManage || s.BookmarkNotes && !next.BookmarkNotes {
		return true
	}
	for _, d := range s.Libraries {
		if !slices.ContainsFunc(next.Libraries, func(v destination) bool { return v.ID == d.ID && v.Visibility == d.Visibility }) {
			return true
		}
	}
	if s.UploadOptions != nil {
		for _, d := range s.UploadOptions.Destinations {
			if next.UploadOptions.find(d.ID).Visibility != d.Visibility {
				return true
			}
		}
	}
	return false
}

func (c *Client) CheckLibraryAccess() { c.CheckLibraryAccessFor("", "") }

// Poll even when the player is reading local bytes. Compare against the
// installed shelf, never install new place revisions under a reader. A
// reset or a paged delta requires a complete, independently staged view.
func (c *Client) CheckLibraryAccessFor(reading, playing string) {
	c.checkCatalog(reading, playing)
	c.saveSoon()
}

type catalogCheck int

const (
	checkSkipped    catalogCheck = iota // nothing was learned, or access ended
	checkSuperseded                     // another check moved the cursor first
	checkApplied
)

func (c *Client) checkCatalog(reading, playing string) catalogCheck {
	if c.Offline() || c.Closed() || c.AccessChanged() || c.stale.Load() {
		return checkSkipped
	}
	c.mu.RLock()
	base, checked, capable := c.shelf.snapshot, c.shelf.checked, c.shelf.PrivateLibrariesV1
	c.mu.RUnlock()
	if !capable || base == "" {
		return checkSkipped
	}
	var page struct {
		identity
		library
		Removed          []string
		Snapshot, Cursor string
	}
	since := checked
	if since == "" {
		since = base
	}
	err := c.get("/v1/catalog?since="+url.QueryEscape(since), 8<<20, &page)
	if err == nil && page.identity != c.sessionInfo().identity {
		c.revokeAccess()
		return checkSkipped
	}
	full := err == gone || err == nil && page.Cursor != ""
	var next library
	if full {
		if err == nil {
			c.fenceCatalogPage(&page.library, page.Removed)
			if c.AccessChanged() {
				return checkSkipped
			}
		}
		err = c.readCatalog(&next)
	} else if err == nil {
		next = page.library
		next.snapshot = page.Snapshot
	}
	if err != nil && err != denied {
		return checkSkipped // retain both the current lease and the last verified cursor
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s := &c.shelf
	if c.Closed() || c.AccessChanged() {
		return checkSkipped
	}
	if s.snapshot != base || s.checked != checked {
		return checkSuperseded
	}
	if err == denied || s.lostAccess(&next) {
		c.revokeAccess()
		return checkSkipped
	}
	if full {
		for id := range s.byID {
			if next.find(id) == nil {
				c.revokeAccess()
				return checkSkipped
			}
		}
	} else {
		for _, id := range page.Removed {
			if s.find(id) != nil {
				c.revokeAccess()
				return checkSkipped
			}
		}
	}
	// Remember changes relative to the displayed shelf even after advancing
	// the poll cursor. They matter if a different book enters use later.
	if s.changedPairs == nil || full {
		s.changedPairs = make(map[string]bool)
	}
	for i := range next.Items {
		b := &next.Items[i]
		old := s.find(b.ID)
		if old == nil {
			continue
		}
		if old.Generation != b.Generation || old.Kind != b.Kind || !b.normalizeAudience(true) {
			c.revokeAccess()
			return checkSkipped
		}
		if old.AudienceRevision != b.AudienceRevision || old.Library != b.Library || old.Visibility != b.Visibility ||
			old.Pair != b.Pair || old.PairRevision != b.PairRevision {
			s.changedPairs[b.ID] = true
		} else {
			delete(s.changedPairs, b.ID)
		}
	}
	for _, id := range []string{reading, playing} {
		if b := s.find(id); b != nil && (s.changedPairs[id] || s.changedPairs[b.Pair]) {
			c.revokeAccess()
			return checkSkipped
		}
	}
	// A waveform can finish while the book is open. It is only a picture, so
	// install it without touching the row's position or player timeline.
	for i := range next.Items {
		b := &next.Items[i]
		if row := s.find(b.ID); row != nil && row.Waveform != b.Waveform {
			row.Waveform = b.Waveform
			c.waves.announced(b.ID, b.Generation)
			c.wavePaths.Add(1)
			c.touched()
		}
	}
	if full {
		c.waves.retry()
	}
	if next.snapshot != "" {
		s.checked = next.snapshot
	}
	return checkApplied
}
