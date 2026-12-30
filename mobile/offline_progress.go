package mobile

import (
	"encoding/json"
	"errors"
	"time"
)

// One review covers one explicit action. Source and Mate are the positions
// before the action, so even a retry after a catalog refresh can check the
// receipt against the original confirmation. Before holds a drained offline
// observation that must be acknowledged before marking its place.
type pendingProgress struct {
	Action              string
	Both, Held          bool
	Source, Mate        place
	Before, OtherBefore *place
	// Pair and follow revisions are specific to the originating edition.
	// Retain the companion's own binding if its observation needs review.
	OtherPairRevision, OtherFollowRevision int64
}

func (row savedBook) pendingPlace() localPlace {
	return localPlace{
		Generation: row.Book.Generation, Base: row.Book.Place.Revision, OtherBase: row.OtherBase,
		PairRevision: row.Book.PairRevision, FollowRevision: row.Book.FollowRevision,
		Pair: row.Book.Pair, OtherGeneration: row.OtherGeneration,
		AudienceRevision: row.Book.AudienceRevision, OtherAudienceRevision: row.OtherAudienceRevision,
	}
}

func (p localPlace) currentBases(b, mate edition) bool {
	return p.Base == b.Place.Revision && p.OtherBase == mate.Place.Revision
}

func (p localPlace) compatible(b edition, mate *edition) bool {
	var other edition
	if mate != nil {
		other = *mate
	}
	if !p.matches(&b) || p.pairChanged(b, mate) || p.audienceChanged(b, mate) {
		return false
	}
	if q := p.Progress; q != nil && (q.Held || progressAllowed(b, other, q.Action, q.Both, true) != nil) {
		return false
	}
	// An interrupted save may itself have advanced the revision. Only the
	// byte-identical request can be retried in that case.
	return p.currentBases(b, other) || p.Request != ""
}

func (p localPlace) beforeMark(b edition, mate *edition, reset bool) (*place, error) {
	if !p.compatible(b, mate) || p.Request != "" {
		return nil, reviewPlaces
	}
	if reset {
		return nil, nil
	}
	if prev := p.Progress; prev != nil {
		// Replacing an unsent status is safe. A reset or a paired
		// decision cannot be collapsed into a different command.
		if prev.Both || prev.Action == "reset" {
			return nil, reviewPlaces
		}
		return prev.Before, nil
	}
	return &p.Device, nil
}

func (c *Client) queueProgress(b, mate edition, action string, both bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.valid(time.Now().Unix()) || !s.local || c.Closed() {
		return locked
	}
	row := s.Books[b.ID]
	p := row.pendingPlace()
	other := c.shelf.find(b.Pair)
	if !p.compatible(b, other) || !row.Book.ProgressActionsV1 {
		return conflict
	}
	q := &pendingProgress{Action: action, Both: both, Source: row.Book.Place, Mate: s.Books[b.Pair].Book.Place}
	old, exists := s.Pending[b.ID]
	companion, paired := s.Pending[b.Pair]
	var err error
	if exists {
		if old.Progress != nil && old.Progress.Both && !both {
			return reviewPlaces
		}
		q.Before, err = old.beforeMark(b, other, action == "reset")
		if err != nil {
			return err
		}
	}
	if paired && (both || companion.Progress != nil && companion.Progress.Both) {
		if !both {
			return reviewPlaces
		}
		q.OtherBefore, err = companion.beforeMark(mate, &b, action == "reset")
		if err != nil {
			return err
		}
		q.OtherPairRevision, q.OtherFollowRevision = companion.PairRevision, companion.FollowRevision
		// The paired action now owns both edits, including any playhead
		// drained just before confirming from the ebook's menu.
		delete(s.Pending, mate.ID)
	}
	p.Progress = q
	p.Device = progressTarget(b, action)
	s.Pending[b.ID] = p
	if err := s.save(); err != nil {
		if exists {
			s.Pending[b.ID] = old
		} else {
			delete(s.Pending, b.ID)
		}
		if paired {
			s.Pending[b.Pair] = companion
		}
		return err
	}
	result := receipt{Place: &p.Device}
	if both {
		value := progressTarget(mate, action)
		result.OtherPlace = &value
	}
	// The saved books remain the confirmed server snapshot. Install only
	// the local projection here, while the manifest lock is held.
	c.applyPlaces(c.shelf.find(b.ID), other, result, true)
	return nil
}

// Recreate the exact local view on a fresh offline launch. An action on
// both has a single review row. A later observation takes precedence over
// that row's projection for its edition.
func (s *store) projectProgress(lib *library) {
	for id, p := range s.Pending {
		b := lib.find(id)
		if !p.matches(b) || p.Progress == nil {
			continue
		}
		mate := lib.find(b.Pair)
		// An uncertain command might already have been overtaken by a
		// server save. Only a newer local observation takes precedence.
		current := p.compatible(*b, mate) && p.Base == b.Place.Revision && p.OtherBase == s.Books[id].OtherBase
		if current || p.Later {
			b.Place = p.Device
		}
		if !current || mate == nil || !p.Progress.Both {
			continue
		}
		if _, newer := s.Pending[mate.ID]; newer {
			continue
		}
		if p.Progress.OtherBefore != nil {
			mate.Place = *p.Progress.OtherBefore
		}
		mate.Place = progressTarget(*mate, p.Progress.Action)
		mate.Place.Updated = p.Device.Updated
	}
}

// A request retained by a previous version must still describe the
// operation shown in the review. Never infer an action from a coordinate.
func (p localPlace) matchesRequest(b edition, mate *edition) bool {
	var wire struct {
		Kind, ID, Item, Generation, Action string
		Both                               *bool
	}
	if json.Unmarshal([]byte(p.Request), &wire) != nil || wire.ID == "" {
		return false
	}
	if q := p.Progress; q != nil && q.Before == nil {
		var other edition
		if mate != nil {
			other = *mate
		}
		if q.OtherBefore == nil {
			b.Place, other.Place = q.Source, q.Mate
			return p.Request == encode(progressFields(wire.ID, q.Action, q.Both, b, other))
		}
		b = other
	}
	return wire.Kind == "place" && wire.Action == "" && wire.Both == nil && wire.Item == b.ID && wire.Generation == b.Generation
}

// Discarding a held mark removes the status decision only. Recreate each
// unacknowledged observation with its original binding for a fresh review.
// The caller holds disk and commits both rows in one manifest write.
func (s *store) restoreObservations(id string, p localPlace, review comparison) {
	q := p.Progress
	restore := (review.Held || review.Unavailable) && (q.Action == "finish" || q.Action == "unfinished")
	// An uncertain request can belong to the first drained position, then
	// to the second, then to the status itself. Only the matching position
	// may retain a retry, and never across an audience or binding change.
	retry := restore && review.Uncertain
	if p.Later || restore && q.Before != nil {
		next := p
		next.Progress, next.Request, next.Later = nil, "", false
		if !p.Later {
			next.Device = *q.Before
		}
		if retry && q.Before != nil {
			next.Request, next.Later = p.Request, p.Later
		}
		s.Pending[id] = next
	}
	if !restore || !q.Both || q.OtherBefore == nil || p.Pair == "" || p.OtherGeneration == "" {
		return
	}
	other := localPlace{
		Device: *q.OtherBefore, Generation: p.OtherGeneration, Pair: id, OtherGeneration: p.Generation,
		Base: p.OtherBase, OtherBase: p.Base, PairRevision: q.OtherPairRevision, FollowRevision: q.OtherFollowRevision,
		AudienceRevision: p.OtherAudienceRevision, OtherAudienceRevision: p.AudienceRevision,
	}
	newer, exists := s.Pending[p.Pair]
	if exists {
		// Subsequent movement on the companion already has a separate
		// review. Only attach a retry to that exact edition and audience.
		if !retry || q.Before != nil || newer.Request != "" || newer.Progress != nil ||
			newer.Generation != other.Generation || newer.Pair != id || newer.PairRevision != other.PairRevision ||
			newer.OtherGeneration != other.OtherGeneration || newer.AudienceRevision != other.AudienceRevision ||
			newer.OtherAudienceRevision != other.OtherAudienceRevision {
			return
		}
		other = newer
	}
	if retry && q.Before == nil {
		other.Request, other.Later = p.Request, exists
	}
	s.Pending[p.Pair] = other
}

// A position and its status are separate transactions. Only the receipt
// for this exact position may supply the next command's base. No network
// work runs under the manifest lock.
func (c *Client) resolveProgress(s *store, b, mate edition, p localPlace) error {
	seen, otherSeen := b.Place.Revision, mate.Place.Revision
	q := *p.Progress
	p.Progress = &q
	for {
		b.Place, mate.Place = q.Source, q.Mate
		source, target, before := b, mate, q.Before
		if before == nil && q.OtherBefore != nil {
			source, target, before = mate, b, q.OtherBefore
		}
		if p.Request == "" {
			if !p.currentBases(b, mate) {
				return conflict
			}
			if before != nil {
				p.Request = reconciliation(source, target, *before)
			} else {
				p.Request = encode(progressFields(uuid(), q.Action, q.Both, b, mate))
			}
			if err := s.saveProgress(b, mate, p); err != nil {
				return err
			}
		}
		r, err := c.request("/v1/change", p.Request, "", "", 128<<10)
		var result receipt
		if err == nil && (json.Unmarshal(r.Data, &result) != nil || result.Place == nil ||
			result.Revision != result.Place.Revision || result.Revision < source.Place.Revision ||
			before == nil && !result.validProgress(q.Action, q.Both, b, mate) ||
			before != nil && !samePosition(source.Kind, *result.Place, *before)) {
			err = invalid
		}
		if err != nil && err != conflict {
			return c.unconfirmedSave()
		}
		p.Request = ""
		if err == conflict {
			q.Held = true
		} else if before != nil {
			if source.ID == b.ID {
				q.Source, p.Base, q.Before = *result.Place, result.Revision, nil
			} else {
				q.Mate, p.OtherBase, q.OtherBefore = *result.Place, result.Revision, nil
			}
			if result.OtherPlace != nil || p.Base < seen || p.OtherBase < otherSeen {
				// A natural completion can change the companion. A lost
				// receipt can also predate a newer save from another device.
				// Neither can authorize the next step on a new revision.
				q.Held = true
			}
		} else {
			p.Progress = nil
			p.Base = result.Revision
			if result.OtherPlace != nil {
				p.OtherBase = result.OtherPlace.Revision
			}
			return c.finishReview(s, b, mate, p, result, nil)
		}
		if err := s.saveProgress(b, mate, p); err != nil {
			c.stale.Store(true)
			return err
		}
		if q.Held {
			if err := c.reloadAfterSave(); err != nil {
				return err
			}
			return errors.New("The server place changed. Review both places again.")
		}
	}
}

func (s *store) saveProgress(b, mate edition, p localPlace) error {
	disk.Lock()
	defer disk.Unlock()
	if !s.valid(time.Now().Unix()) {
		return locked
	}
	id := b.ID
	previous := s.Pending[id]
	// Keep a distinct copy so advancing a step cannot mutate an earlier
	// persisted review or a concurrent Downloads snapshot.
	q := *p.Progress
	p.Progress = &q
	s.Pending[id] = p
	if err := s.saveReview(b, mate, &q.Source, &q.Mate, q.Both); err != nil {
		s.Pending[id] = previous
		return err
	}
	return nil
}
