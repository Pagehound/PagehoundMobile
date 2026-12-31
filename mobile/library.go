package mobile

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

type track struct {
	Bytes           int64
	MIME, SHA256    string
	Offset, Seconds float64
}
type chapter struct {
	Start float64
	Title string
}
type place struct {
	Revision, Updated int64
	Spine             *int
	Paragraph         int
	Seconds           float64
	Finished, Manual  bool
	Anchor            json.RawMessage
}
type mark struct {
	ID, Label string
	Spine     *int
	Paragraph int
	Seconds   float64
}
type job struct {
	ID, State, Note, Cause string
	Revision               int64
	Progress               int
	CanCancel              *bool `json:",omitempty"`
}
type section struct {
	Words  int
	SHA256 string
}
type profile struct {
	Version int
	Spine   []section
}
type series struct{ ID, Name, Number string }
type person struct{ ID, Name string }
type collection struct {
	ID, Name string
	Items    []string
	Shared   bool
	Revision int64
}
type hold struct {
	ID       string
	Revision int64
	Seconds  float64
}
type prior struct {
	Place      place
	OtherPlace *place
}
type removed struct {
	Mark            mark
	Until, Revision int64
}
type edition struct {
	ProgressActionsV1                                                         bool
	Visibility, LibraryID                                                     string
	AudienceRevision                                                          int64
	SharingActions                                                            []string
	Library, Number, Subtitle, Publisher, PublishedYear, Language, ISBN, ASIN string
	SeriesList                                                                []series
	Contributors                                                              []person
	Genres, Tags, Narrators                                                   []string
	MetadataRevision                                                          int64
	Held                                                                      []hold
	Previous                                                                  *prior
	Removed                                                                   *removed

	// Local queue identity, changed only when playback must adopt a new
	// position. Never sent to Pagehound or used as a server revision.
	Timeline                                                        int64
	ID, Generation, Title, Author, Kind, Pair, Description, Series  string
	Added                                                           int64
	Tracks                                                          []track
	Chapters                                                        []chapter
	Place                                                           place
	Rating                                                          int
	RatingRevision, PairRevision, BookmarksRevision, FollowRevision int64
	Bookmarks                                                       []mark
	Follow, MapID                                                   string
	Tied, MigrationHeld, ListeningHeld                              bool
	Analysis                                                        *job
	TextProfile                                                     *profile
	Waveform                                                        string
	Copies                                                          []string // other EPUBs with the same text
	Work                                                            string   // the book, set only for the apps
	Stored                                                          bool     // complete on this device, set only offline
}

func (b edition) duration() float64 {
	if len(b.Tracks) == 0 {
		return 0
	}
	last := b.Tracks[len(b.Tracks)-1]
	return last.Offset + last.Seconds
}

type library struct {
	PrivateLibrariesV1                                                                       bool
	UploadOptions                                                                            *uploadOptions
	snapshot, checked                                                                        string
	taken                                                                                    int64 // when a complete catalog arrived
	losses                                                                                   int64 // revocations that this walk itself found
	changedPairs                                                                             map[string]bool
	RecordingIDs                                                                             []string
	Metadata, Admin, Invite, Upload, Convert, Install, NativeManage, BookmarkNotes, MarkRead bool
	FinishRevision                                                                           int64
	Libraries                                                                                []destination
	Collections                                                                              []collection

	Download, Manage, Analyze bool
	Username                  string
	Items                     []edition
	byID                      map[string]int
	work                      map[string]string // books of the whole catalog, behind a filter
}

var hexDigest = regexp.MustCompile("^[a-f0-9]{64}$")

func (s *library) find(id string) *edition {
	if i, ok := s.byID[id]; ok {
		return &s.Items[i]
	}
	return nil
}
func (c *Client) item(id string) (edition, bool) {
	if c.AccessChanged() {
		return edition{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if b := c.shelf.find(id); b != nil {
		return *b, true
	}
	return edition{}, false
}
func encode(v any) string { data, _ := json.Marshal(v); return string(data) }
func (c *Client) View() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.AccessChanged() {
		return encode(library{})
	}
	view := c.displayed()
	view.Items = slices.Clone(view.Items)
	work := view.works()
	for i := range view.Items {
		view.Items[i].Work = work[view.Items[i].ID]
	}
	view.selectRecordings(c.local)
	return encode(struct {
		library
		CopiesRevision int64
	}{view, c.copiesRevision.Load()})
}
func (c *Client) Reload() error {
	c.writes.Lock()
	defer c.writes.Unlock()
	return c.load()
}

// OpenLibrary is only for an authenticated, unpublished client. An empty
// string means the catalog is still changing. Even an empty shelf is JSON.
func (c *Client) OpenLibrary() (string, error) {
	if c.unverified.Load() {
		if err := c.verifyServer(); err != nil {
			return "", err
		}
	}
	if err := c.Reload(); err != nil {
		if err == gone && !c.Closed() {
			return "", nil
		}
		return "", err
	}
	return c.View(), nil
}

var savedBusy = errors.New("Your change was saved. The library is still updating. Refresh again shortly.")

func (c *Client) reloadAfterSave() error {
	c.stale.Store(true)
	if err := c.load(); err != gone {
		return err
	}
	return savedBusy
}

var walkDelay = 300 * time.Millisecond

// The caller holds writes. Only restart the read, never the preceding
// mutation. Let a slow first walk finish, but bound the cost of restarts.
func (c *Client) load() error {
	start := time.Now()
	for attempt := 0; ; attempt++ {
		if err := c.walkCatalog(); err != gone {
			return err
		}
		delay := walkDelay << attempt
		if attempt >= 4 || time.Since(start)+delay >= 15*time.Second {
			return gone
		}
		select {
		case <-c.ctx.Done():
			return cancelled
		case <-time.After(delay):
		}
	}
}

func (s *library) sameAccess(p *library) bool {
	return s.PrivateLibrariesV1 == p.PrivateLibrariesV1 && s.UploadOptions.equal(p.UploadOptions) && s.Download == p.Download && s.Manage == p.Manage && s.Analyze == p.Analyze &&
		s.Metadata == p.Metadata && s.Admin == p.Admin && s.Invite == p.Invite &&
		s.Upload == p.Upload && s.Convert == p.Convert && s.Install == p.Install &&
		s.NativeManage == p.NativeManage && s.BookmarkNotes == p.BookmarkNotes && slices.Equal(s.Libraries, p.Libraries)
}

// Nothing is on screen from this login yet.
func (c *Client) cold() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.shelf.byID == nil
}

func (c *Client) walkCatalog() error {
	var s library
	round := c.accessRound.Load()
	if err := c.readCatalog(&s); err != nil {
		// A catalog that changed during the walk says nothing about access
		// to books that aren't shown yet, like a saved offline library.
		if err == denied || err == gone && !c.cold() {
			c.revokeAccess()
		}
		return err
	}
	s.taken = time.Now().Unix()
	disk.Lock()
	account, attached := c.sessionAccount, c.ownsWaves()
	disk.Unlock()
	var p packed
	if attached {
		p = packCatalog(&s, accountScope(account, s.PrivateLibrariesV1))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Closed() {
		return expired
	}
	// An answer from before a revocation can't undo it. Ask again.
	if !c.commitCatalog(&s, p, round+s.losses) {
		return gone
	}
	c.timeline++
	for i := range s.Items {
		s.Items[i].Timeline = c.timeline
	}
	c.shelf = s
	c.revoked.Store(false)
	c.preview = nil
	c.stale.Store(false)
	c.failedPlaces = nil
	c.waves.retry()
	c.waveCheck = nil
	c.rejected = nil
	c.active = nil
	return nil
}

// Stage a complete authorized snapshot without installing it or resetting
// the player's timeline. A background comparison may abandon an expired
// cursor and try again without locking a still-authorized library.
func (c *Client) readCatalog(s *library) error {
	path := "/v1/catalog"
	snapshot := ""
	losses := int64(0)
	defer func() { s.losses = losses }()
	for n := 0; n < 1000; n++ {
		var page struct {
			identity
			library
			Snapshot, Cursor string
		}
		if err := c.get(path, 8<<20, &page); err != nil {
			return err
		}
		if !page.identity.complete() {
			return invalid
		}
		login := c.sessionInfo()
		if page.identity != login.identity {
			c.endSession()
			return expired
		}
		if page.PrivateLibrariesV1 != login.PrivateLibrariesV1 || page.PrivateLibrariesV1 != (page.UploadOptions != nil) || !page.UploadOptions.valid() {
			c.revokeAccess()
			return invalid
		}
		// An attempt behind an offline library can be thrown away before it is
		// installed, so its first page counts even when it is the only one.
		if n == 0 && (page.Cursor != "" || c.cold()) || n > 0 && !s.sameAccess(&page.library) {
			if c.fenceCatalogPage(&page.library, nil) {
				losses++
			}
		}
		if n == 0 {
			*s = page.library
			s.Items = []edition{}
			s.byID = make(map[string]int)
			snapshot = page.Snapshot
			s.snapshot = snapshot
		}
		if page.Snapshot == "" {
			return invalid
		}
		if page.Snapshot != snapshot || !s.sameAccess(&page.library) {
			return gone
		}
		for _, b := range page.Items {
			if !b.normalizeAudience(s.PrivateLibrariesV1) {
				c.revokeAccess()
				return invalid
			}
			if !keyPattern.MatchString(b.ID) || s.find(b.ID) != nil || b.Generation == "" || len(b.Tracks) == 0 || (b.Kind != "audio" && b.Kind != "epub") {
				return invalid
			}
			offset := 0.0
			for _, t := range b.Tracks {
				if t.Bytes < 1 || !hexDigest.MatchString(t.SHA256) || math.Abs(t.Offset-offset) > .01 || (b.Kind == "audio" && t.Seconds <= 0) {
					return invalid
				}
				offset += t.Seconds
			}
			if len(b.SeriesList) == 0 && b.Series != "" {
				b.SeriesList = []series{{Name: b.Series, Number: b.Number}}
			}
			if len(b.Contributors) == 0 && b.Author != "" {
				b.Contributors = []person{{Name: b.Author}}
			}
			b.Copies, b.Work = cleanCopies(b.Copies), ""
			s.byID[b.ID] = len(s.Items)
			s.Items = append(s.Items, b)
		}
		if page.Cursor == "" {
			for _, b := range s.Items {
				if b.Pair != "" {
					p := s.find(b.Pair)
					if p == nil || p.Pair != b.ID || p.Kind == b.Kind {
						return invalid
					}
				}
			}
			return nil
		}
		path = "/v1/catalog?cursor=" + url.QueryEscape(page.Cursor)
	}
	return invalid
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Poll only job state for the displayed pair. Never silently replace the
// position revisions beneath a player or a reader.
func (c *Client) Poll(id string) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	b, ok := c.item(id)
	if !ok {
		return missing
	}
	return c.updateJob(b)
}
func (c *Client) updateJob(b edition) error {
	var fresh edition
	if err := c.get("/v1/items/"+b.ID, 8<<20, &fresh); err != nil {
		return err
	}
	if fresh.ID != b.ID || fresh.Generation != b.Generation || fresh.Pair != b.Pair || fresh.PairRevision != b.PairRevision ||
		fresh.AudienceRevision != b.AudienceRevision {
		return conflict
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Closed() {
		return expired
	}
	if c.AccessChanged() {
		return conflict
	}
	changed := b.MapID != fresh.MapID || b.ProgressActionsV1 != fresh.ProgressActionsV1
	if row := c.shelf.find(b.ID); row != nil {
		row.ProgressActionsV1 = fresh.ProgressActionsV1
	}
	for _, id := range []string{b.ID, b.Pair} {
		if row := c.shelf.find(id); row != nil {
			if row.MapID != fresh.MapID {
				c.active = nil
				row.Tied = false
			}
			row.Analysis = fresh.Analysis
			row.MapID = fresh.MapID
			if row.Kind == "epub" && fresh.Kind == "epub" {
				row.TextProfile = fresh.TextProfile
			}
		}
	}
	if changed {
		return c.refreshDownloads(&c.shelf)
	}
	return nil
}

type fields = map[string]any
type receipt struct {
	Revision, OtherRevision int64
	Place, OtherPlace       *place
	Previous, OtherPrevious *prior
	Bookmark                string
	UndoUntil               int64
	Tied                    bool
}

// Change is serialized with reloads and receipts. Position values always
// describe the direct source, never the other format's projected position.
func (c *Client) Change(id, kind, value string, seconds float64, spine, paragraph int) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	return c.change(id, kind, value, seconds, spine, paragraph)
}

// Playback serializes native playhead observations with reading receipts.
// An observation queued before a companion move belongs to the old timeline,
// even if its native callback runs after the new server revision is installed.
func (c *Client) Playback(id string, timeline int64, seconds float64, value string) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.Closed() {
		return expired
	}
	if c.AccessChanged() {
		return conflict
	}
	b, ok := c.item(id)
	if !ok || b.Kind != "audio" {
		return missing
	}
	if b.Timeline != timeline {
		return nil
	}
	return c.change(id, "place", value, seconds, 0, 0)
}

func (c *Client) change(id, kind, value string, seconds float64, spine, paragraph int) (failure error) {
	if kind == "place" && value != "consent" {
		// Playback drops observations from older timelines before reaching
		// this point. Only a real save of the same edition can replace a loss.
		defer func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if failure == nil {
				delete(c.failedPlaces, id)
			} else if !c.Closed() {
				if c.failedPlaces == nil {
					c.failedPlaces = map[string]bool{}
				}
				c.failedPlaces[id] = true
			}
		}()
	}
	if c.stale.Load() {
		return conflict
	}
	if c.Closed() {
		return expired
	}
	b, ok := c.item(id)
	if !ok {
		return missing
	}
	mate, _ := c.item(b.Pair)
	if c.Offline() && kind != "place" {
		return onlineOnly
	}
	if kind == "join" {
		mate, ok = c.item(value)
		personal := b.Visibility == "private" || mate.Visibility == "private"
		if !ok || mate.Kind == b.Kind || mate.Pair == b.ID || !personal && (mate.Pair != "" || b.Pair != "") {
			return conflict
		}
	}
	c.mu.RLock()
	manage, download, analyze := c.shelf.Manage, c.shelf.Download, c.shelf.Analyze
	c.mu.RUnlock()
	f := fields{"kind": kind, "item": id, "generation": b.Generation, "pairRevision": b.PairRevision}
	if mate.ID != "" {
		f["otherGeneration"] = mate.Generation
	}
	if (kind == "join" || kind == "separate" || kind == "analysis") && c.sessionInfo().PrivateLibrariesV1 {
		f["audienceRevision"] = b.AudienceRevision
		f["otherAudienceRevision"] = mate.AudienceRevision
	}
	switch kind {
	case "join", "separate":
		if (!manage && b.Visibility != "private" && mate.Visibility != "private") || mate.ID == "" {
			return denied
		}
		f["base"] = b.PairRevision
		f["other"] = mate.ID
		f["otherBase"] = mate.PairRevision
	case "rating":
		if seconds < 0 || seconds > 5 || math.Trunc(seconds) != seconds {
			return invalid
		}
		f["base"] = b.RatingRevision
		f["stars"] = int(seconds)
		if mate.ID != "" {
			f["otherBase"] = mate.RatingRevision
		}
	case "analysis":
		if mate.ID == "" || mate.Pair != b.ID {
			return conflict
		}
		// A request goes to another reader for approval. Only shared
		// editions can be sent through that workflow.
		if !canAnalyze(b, mate, value, analyze) {
			return denied
		}
		f["base"] = int64(0)
		f["action"] = value
		if j := b.Analysis; j != nil {
			f["base"] = j.Revision
			f["job"] = j.ID
		}
	case "follow":
		f["base"] = b.FollowRevision
		f["mode"] = value
	case "unbookmark":
		f["base"] = b.BookmarksRevision
		f["bookmark"] = value
	case "place", "bookmark":
		if kind == "bookmark" && len(value) > 300 {
			return invalid
		}
		if b.Kind == "audio" {
			if math.IsNaN(seconds) || seconds < 0 || seconds > b.duration()+1 {
				return invalid
			}
			f["seconds"] = min(seconds, b.duration())
		} else {
			if !download || spine < 0 || paragraph < 0 || spine >= 4096 || paragraph > 100000 {
				return invalid
			}
			f["spine"] = spine
			f["paragraph"] = paragraph
			if word, ok := c.word(b, spine, paragraph); ok {
				f["anchor"] = fields{"generation": b.Generation, "version": 1, "word": word}
			}
		}
		if kind == "bookmark" {
			f["base"] = b.BookmarksRevision
			f["label"] = value
			break
		}
		if !c.Offline() && value != "consent" && c.interrupted(id) {
			return c.rememberPlace(b, devicePlace(b, seconds, spine, paragraph, value == "finished", f["anchor"]), "")
		}
		if !c.Offline() && (c.hasPending(id) || c.hasPending(b.Pair)) {
			return reviewPlaces
		}
		if c.Offline() {
			if value == "consent" {
				return onlineOnly
			}
			return c.rememberPlace(b, devicePlace(b, seconds, spine, paragraph, value == "finished", f["anchor"]), "")
		}
		f["base"] = b.Place.Revision
		f["finished"] = value == "finished"
		if mate.ID != "" {
			f["otherBase"] = mate.Place.Revision
			f["followRevision"] = b.FollowRevision
			f["mapId"] = ""
			if value == "finished" && b.Kind == "audio" && b.unheld(mate) {
				// Mark-read is a server preference independent of follow mode.
				f["mapId"] = b.MapID
			} else if b.MapID != "" && b.Follow != "apart" && b.unheld(mate) {
				if b.Kind == "audio" && (b.Follow == "together" || value == "consent") {
					_ = c.prepare(mate, b)
				}
				if c.hasMap(b.MapID) {
					f["mapId"] = b.MapID
				}
			}
			if value == "consent" {
				if f["mapId"] == "" || (b.Kind == "epub" && f["anchor"] == nil) || (b.Kind == "audio" && c.Cue(id, seconds) < 0) {
					return errors.New("There’s no matching passage here. Try another position.")
				}
				f["consent"] = true
			}
		}
	default:
		return invalid
	}
	op := uuid()
	f["id"] = op
	result, err := c.sendChange(f, kind == "place")
	if kind == "place" && err == offline {
		if value != "consent" && c.canDefer(b) {
			// The request might already be committed. Preserve its exact UUID
			// and body separately from the latest local reading position.
			saveErr := c.rememberPlace(b, devicePlace(b, seconds, spine, paragraph, value == "finished", f["anchor"]), encode(f))
			if saveErr == nil {
				return nil
			}
			err = saveErr
		}
		c.stale.Store(true)
	}
	if err != nil {
		return err
	}
	if kind == "place" && !result.validObservation(b, mate) {
		c.stale.Store(true)
		return invalid
	}
	if kind == "join" || kind == "separate" {
		return c.reloadAfterSave()
	}
	if kind == "analysis" {
		if err := c.updateJob(b); err != nil {
			c.reject("analysis/" + id)
			return err
		}
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Closed() {
		return expired
	}
	row := c.shelf.find(id)
	other := c.shelf.find(b.Pair)
	switch kind {
	case "rating":
		row.Rating = int(seconds)
		row.RatingRevision = result.Revision
		if other != nil {
			other.Rating = row.Rating
			other.RatingRevision = result.OtherRevision
		}
		c.touched()
	case "follow":
		row.Follow = value
		row.FollowRevision = result.Revision
		row.Tied = false
		if other != nil {
			other.Follow = value
			other.FollowRevision = result.OtherRevision
			other.Tied = false
		}
		return c.rememberConfirmed(row, other)
	case "place":
		c.applyPlaces(row, other, result, false)
		return c.rememberConfirmed(row, other)
	case "bookmark":
		row.Removed = nil
		row.BookmarksRevision = result.Revision
		row.Bookmarks = append(row.Bookmarks, mark{ID: op, Label: strings.TrimSpace(value), Spine: &spine, Paragraph: paragraph, Seconds: seconds})
		c.touched()
	case "unbookmark":
		row.BookmarksRevision = result.Revision
		var marks []mark
		for _, m := range row.Bookmarks {
			if m.ID != value {
				marks = append(marks, m)
			}
		}
		row.Bookmarks = marks
		c.touched()
	}
	return nil
}

// TrackAt resolves a book position to a zero-based queue index.
func (c *Client) TrackAt(id string, seconds float64) int {
	b, ok := c.item(id)
	if !ok {
		return -1
	}
	return max(0, sort.Search(len(b.Tracks), func(i int) bool { return b.Tracks[i].Offset > seconds })-1)
}

func devicePlace(b edition, seconds float64, spine, paragraph int, finished bool, anchor any) place {
	p := place{Finished: finished}
	if b.Kind == "audio" {
		p.Seconds = min(seconds, b.duration())
	} else {
		p.Spine = &spine
		p.Paragraph = paragraph
		if anchor != nil {
			p.Anchor = json.RawMessage(encode(anchor))
		}
	}
	return p
}
