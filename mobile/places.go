package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type comparison struct {
	ProgressAction                            string
	Both, Held                                bool
	ID, Title, Device, Server, Review         string
	Changed, Uncertain, Later                 bool
	PairChanged, AudienceChanged, Unavailable bool
}

func formatName(kind string) string {
	if kind == "audio" {
		return "Audiobook"
	}
	return "Ebook"
}

func describePlace(b edition, p place) string {
	where := describePosition(b, p)
	if p.Finished {
		return "Finished · " + where
	}
	return where
}

func describePosition(b edition, p place) string {
	if b.Kind == "audio" {
		sec := int(p.Seconds)
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	if p.Spine == nil {
		return "Beginning"
	}
	return fmt.Sprintf("Section %d, paragraph %d", *p.Spine+1, p.Paragraph+1)
}

// A matching file generation does not identify the same edition. A
// replacement copy may have identical bytes, or the original pair may
// have been separated and joined again while this device was offline.
func (p localPlace) pairChanged(b edition, mate *edition) bool {
	if p.Pair != b.Pair || p.PairRevision != b.PairRevision {
		return true
	}
	if mate == nil {
		return b.Pair != "" || p.OtherGeneration != ""
	}
	return mate.ID != p.Pair || mate.Pair != b.ID || mate.Generation != p.OtherGeneration
}

func (p localPlace) audienceChanged(b edition, mate *edition) bool {
	return b.AudienceRevision != p.AudienceRevision || mate != nil && mate.AudienceRevision != p.OtherAudienceRevision
}

// Review tokens include the permission to submit. An older server, replaced
// pair or new revision must leave a pending progress command intact.
func (s *store) comparison(b edition, mate *edition, p localPlace) comparison {
	v := comparison{
		ID: b.ID, Title: b.Title + " · " + formatName(b.Kind),
		Device: describePlace(b, p.Device), Server: describePlace(b, b.Place), Later: p.Later,
		PairChanged: p.pairChanged(b, mate), AudienceChanged: p.audienceChanged(b, mate),
	}
	v.Changed = v.PairChanged || v.AudienceChanged || p.Base != b.Place.Revision ||
		mate != nil && p.OtherBase != mate.Place.Revision || p.Progress == nil && p.FollowRevision != b.FollowRevision
	v.Uncertain = p.Request != "" && !v.AudienceChanged && !v.PairChanged
	if q := p.Progress; q != nil {
		v.ProgressAction, v.Both = q.Action, q.Both
		v.Held = !p.compatible(b, mate)
		if q.Both && mate != nil && !v.PairChanged && !v.AudienceChanged {
			other := q.Mate
			if q.OtherBefore != nil {
				other = *q.OtherBefore
			}
			if q.Action == "reset" {
				other = place{}
			}
			v.Device += "\n" + formatName(mate.Kind) + " · " + describePosition(*mate, other)
			v.Server += "\n" + formatName(mate.Kind) + " · " + describePlace(*mate, mate.Place)
		}
	}
	if earlier := s.Pending[b.Pair].Progress; earlier != nil && earlier.Both {
		v.Held = true
	}
	if p.Request != "" && !p.matchesRequest(b, mate) {
		v.Held = true
		v.Uncertain = false
	}
	v.Review = hashName(encode([]any{b.ID, b.Generation, b.AudienceRevision, b.Pair, b.PairRevision,
		b.FollowRevision, b.Place, mateIdentity(mate), p, v.Held}))
	return v
}

func mateIdentity(mate *edition) any {
	if mate == nil {
		return nil
	}
	return []any{mate.ID, mate.Generation, mate.AudienceRevision, mate.PairRevision, mate.Place.Revision}
}
func (c *Client) canDefer(b edition) bool {
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	return s.valid(time.Now().Unix()) && s.Books[b.ID].Book.Generation == b.Generation
}
func (c *Client) interrupted(id string) bool {
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	return s.owns() && s.deferred[id]
}
func (c *Client) hasPending(id string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.owns() {
		return false
	}
	p, ok := s.Pending[id]
	return ok && p.matches(c.shelf.find(id))
}

// Called under the same write serializer as server changes. Keep the
// original bases even after multiple offline sessions and catalog refreshes.
func (c *Client) rememberPlace(b edition, p place, request string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.owns() || c.Closed() {
		return locked
	}
	row, ok := s.Books[b.ID]
	if !ok || row.Book.Generation != b.Generation {
		return onlineOnly
	}
	pending, exists := s.Pending[b.ID]

	old := pending
	if exists && !pending.matches(&b) {
		return conflict
	}
	if !exists {
		pending = row.pendingPlace()
	}
	if q := pending.Progress; q != nil && pending.Request == "" && !q.Both && q.Action != "reset" &&
		pending.compatible(b, c.shelf.find(b.Pair)) {
		// A new direct observation supersedes an unsent manual status.
		pending.Progress = nil
	}
	if pending.Request != "" || pending.Progress != nil {
		pending.Later = true
	}
	if request != "" {
		pending.Request = request
	}
	p.Revision = pending.Base
	p.Updated = time.Now().UnixMilli()
	pending.Device = p
	s.Pending[b.ID] = pending
	if err := s.save(); err != nil {
		if exists {
			s.Pending[b.ID] = old
		} else {
			delete(s.Pending, b.ID)
		}
		return err
	}
	if !s.local {
		if s.deferred == nil {
			s.deferred = map[string]bool{}
		}
		s.deferred[b.ID] = true
		return nil
	}
	local := c.shelf.find(b.ID)
	local.Place = p
	local.Tied = false
	if mate := c.shelf.find(b.Pair); mate != nil {
		mate.Tied = false
	}
	return nil
}
func (c *Client) rememberConfirmed(b, mate *edition) error {
	c.touched()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.owns() || s.local {
		return nil
	}
	dirty := false
	for _, row := range []*edition{b, mate} {
		if row == nil {
			continue
		}
		if saved, ok := s.Books[row.ID]; ok {
			s.Books[row.ID] = snapshot(*row, c.shelf.find(row.Pair), saved.Size)
			dirty = true
		}
	}
	if dirty && s.save() != nil {
		c.pauseStorage(s)
	}
	return nil
}
func reconciliation(b, mate edition, p place) string {
	f := fields{"id": uuid(), "kind": "place", "item": b.ID, "generation": b.Generation, "base": b.Place.Revision, "pairRevision": b.PairRevision, "finished": p.Finished, "mapId": ""}
	if b.Kind == "audio" {
		f["seconds"] = p.Seconds
	} else {
		f["spine"] = p.Spine
		f["paragraph"] = p.Paragraph
		if p.Anchor != nil {
			f["anchor"] = p.Anchor
		}
	}
	if mate.ID != "" {
		f["otherGeneration"] = mate.Generation
		f["otherBase"] = mate.Place.Revision
		f["followRevision"] = b.FollowRevision
	}
	return encode(f)
}

// Never expose a removed title, identifiers or a replacement's position.
// This opaque local key is outside the server's edition ID alphabet.
const unavailablePrefix = "held:"

func (s *store) unavailablePlace(id string, p localPlace) comparison {
	token := hashName(encode([]any{s.account(), id, p}))
	b := edition{Kind: "audio"}
	if p.Device.Spine != nil {
		b.Kind = "epub"
	}
	return comparison{ID: unavailablePrefix + token, Review: token, Unavailable: true,
		Title: "Unavailable book", Device: describePlace(b, p.Device)}
}

func (c *Client) discardUnavailable(key, review string) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.valid(time.Now().Unix()) || c.AccessChanged() {
		return locked
	}
	for id, p := range s.Pending {
		if p.matches(c.shelf.find(id)) {
			continue
		}
		row := s.unavailablePlace(id, p)
		if row.ID == key && row.Review == review {
			return s.discardPlace(id, p, row)
		}
	}
	return conflict
}

func (s *store) discardPlace(id string, p localPlace, review comparison) error {
	other, paired := s.Pending[p.Pair]
	delete(s.Pending, id)
	if p.Progress != nil {
		s.restoreObservations(id, p, review)
	}
	if err := s.save(); err != nil {
		s.Pending[id] = p
		if paired {
			s.Pending[p.Pair] = other
		} else {
			delete(s.Pending, p.Pair)
		}
		return err
	}
	delete(s.deferred, id)
	return nil
}

// The user reviews both places before choosing. Never substitute a newer
// base under that choice. The server can still reject a concurrent move.
func (c *Client) ResolveDownload(id, choice, review string) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.Offline() || c.stale.Load() || c.Closed() {
		return onlineOnly
	}
	if strings.HasPrefix(id, unavailablePrefix) {
		if choice != "server" {
			return conflict
		}
		return c.discardUnavailable(id, review)
	}
	b, found := c.item(id)
	if !found {
		return missing
	}
	mate, _ := c.item(b.Pair)
	s := c.cache.Load()
	disk.Lock()
	if !s.valid(time.Now().Unix()) {
		disk.Unlock()
		return locked
	}
	p, ok := s.Pending[id]
	if !ok || !p.matches(&b) {
		disk.Unlock()
		return conflict
	}
	var companion *edition
	if mate.ID != "" {
		companion = &mate
	}
	current := s.comparison(b, companion, p)
	if review != current.Review {
		disk.Unlock()
		return errors.New("The places changed. Check both before choosing again.")
	}
	if choice == "server" {
		err := s.discardPlace(id, p, current)
		disk.Unlock()
		if err == nil {
			return c.reloadAfterSave()
		}
		return err
	}
	if current.Held || current.PairChanged || choice != "device" && choice != "retry" || current.Uncertain != (choice == "retry") {
		disk.Unlock()
		return conflict
	}
	if p.Progress != nil {
		disk.Unlock()
		return c.resolveProgress(s, b, mate, p)
	}
	if choice == "device" {
		// Promotion can preserve a pair. A fresh review may save the
		// reader's place, but never replay an earlier audience's request.
		before := p
		p.AudienceRevision, p.OtherAudienceRevision = b.AudienceRevision, mate.AudienceRevision
		p.Later = false
		p.Request = reconciliation(b, mate, p.Device)
		s.Pending[id] = p
		if err := s.save(); err != nil {
			s.Pending[id] = before
			disk.Unlock()
			return err
		}
	}
	disk.Unlock()
	r, err := c.request("/v1/change", p.Request, "", "", 128<<10)
	var result receipt
	if err == nil && (json.Unmarshal(r.Data, &result) != nil || result.Place == nil || result.Place.Revision != result.Revision) {
		err = invalid
	}
	if err != nil && err != conflict {
		return c.unconfirmedSave()
	}
	return c.finishReview(s, b, mate, p, result, err)
}

func (c *Client) unconfirmedSave() error {
	if !c.Closed() {
		_ = c.load()
	}
	return errors.New("The save is unconfirmed. Refresh or retry this exact save.")
}

// Commit the receipt and queue state together. A lost connection during
// the subsequent catalog refresh must not resurrect an old place offline.
// Replaying a receipt may return an earlier revision than the latest catalog.
func (s *store) saveReview(b, mate edition, source, companion *place, both bool) error {
	original, other := s.Books[b.ID], s.Books[mate.ID]
	advance := func(item edition, saved savedBook, own, peer *place) {
		if item.ID == "" || saved.Book.ID != item.ID || saved.Book.Generation != item.Generation ||
			saved.Book.Pair != item.Pair || saved.Book.PairRevision != item.PairRevision ||
			saved.Book.AudienceRevision != item.AudienceRevision {
			return
		}
		if own != nil && own.Revision > saved.Book.Place.Revision {
			saved.Book.Place = *own
		}
		if peer != nil && peer.Revision > saved.OtherBase {
			saved.OtherBase = peer.Revision
		}
		s.Books[item.ID] = saved
	}
	advance(b, original, source, companion)
	advance(mate, other, companion, source)
	// Each acknowledged step can advance its companion's pending edit,
	// including a playhead drained before a later status change.
	prior, pending := s.Pending[mate.ID]
	if source != nil && pending && prior.matches(&mate) && !prior.pairChanged(mate, &b) &&
		!prior.audienceChanged(mate, &b) && prior.OtherBase == b.Place.Revision && prior.Request == "" {
		next := prior
		if source.Revision > prior.OtherBase {
			next.OtherBase = source.Revision
			if prior.Progress != nil {
				q := *prior.Progress
				q.Mate = *source
				next.Progress = &q
			}
		}
		if both && companion != nil && prior.Base == mate.Place.Revision && companion.Revision > prior.Base {
			next.Base = companion.Revision
		}
		s.Pending[mate.ID] = next
	}
	if err := s.save(); err != nil {
		if pending {
			s.Pending[mate.ID] = prior
		}
		if original.Book.ID != "" {
			s.Books[b.ID] = original
		}
		if other.Book.ID != "" {
			s.Books[mate.ID] = other
		}
		return err
	}
	return nil
}

func (c *Client) finishReview(s *store, b, mate edition, p localPlace, result receipt, err error) error {
	id := b.ID
	disk.Lock()
	if !s.owns() {
		disk.Unlock()
		return locked
	}
	before := s.Pending[id]
	delete(s.deferred, id)
	if err == conflict || p.Later {
		p.Request = ""
		p.Later = false
		s.Pending[id] = p
	} else {
		delete(s.Pending, id)
	}
	writeErr := s.saveReview(b, mate, result.Place, result.OtherPlace, before.Progress != nil && before.Progress.Both)
	if writeErr != nil {
		s.Pending[id] = before
	}
	disk.Unlock()
	if writeErr != nil {
		c.stale.Store(true)
		return writeErr
	}
	if loadErr := c.reloadAfterSave(); loadErr != nil {
		return loadErr
	}
	if err != nil {
		return errors.New("The server place changed. Review both places again.")
	}
	return nil
}
