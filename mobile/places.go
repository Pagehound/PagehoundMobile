package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type comparison struct {
	ID, Title, Device, Server string
	Changed, Uncertain        bool
}

func describePlace(b edition, p place) string {
	if p.Finished {
		return "Finished"
	}
	if b.Kind == "audio" {
		sec := int(p.Seconds)
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	if p.Spine == nil {
		return "Beginning"
	}
	return fmt.Sprintf("Section %d, paragraph %d", *p.Spine+1, p.Paragraph+1)
}
func comparePlaces(b edition, mate *edition, p localPlace) comparison {
	changed := p.Base != b.Place.Revision || p.PairRevision != b.PairRevision || p.FollowRevision != b.FollowRevision || p.Pair != b.Pair
	if mate != nil {
		changed = changed || p.OtherBase != mate.Place.Revision || p.OtherGeneration != mate.Generation
	}
	return comparison{b.ID, b.Title + " · " + map[bool]string{true: "Audio", false: "EPUB"}[b.Kind == "audio"], describePlace(b, p.Device), describePlace(b, b.Place), changed, p.Request != ""}
}
func (c *Client) hasPending(id string) bool {
	disk.Lock()
	defer disk.Unlock()
	s := c.cache.Load()
	if !s.owns() {
		return false
	}
	_, ok := s.Pending[id]
	return ok
}

// Called under the same write serializer as server changes. Keep the
// original bases even after multiple offline sessions and catalog refreshes.
func (c *Client) rememberPlace(b edition, p place) error {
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
	if pending.Request != "" {
		return errors.New("Review the unconfirmed place in Downloads first.")
	}
	old := pending
	if !exists {
		pending = localPlace{Base: row.Book.Place.Revision, OtherBase: row.OtherBase, PairRevision: row.Book.PairRevision, FollowRevision: row.Book.FollowRevision, Pair: row.Book.Pair, OtherGeneration: row.OtherGeneration}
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
	local := c.shelf.find(b.ID)
	local.Place = p
	local.Tied = false
	if mate := c.shelf.find(b.Pair); mate != nil {
		mate.Tied = false
	}
	return nil
}
func (c *Client) rememberConfirmed(b, mate *edition) error {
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
	if dirty {
		return s.save()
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
	}
	if mate.ID != "" {
		f["otherGeneration"] = mate.Generation
		f["otherBase"] = mate.Place.Revision
		f["followRevision"] = b.FollowRevision
	}
	return encode(f)
}

// The user reviews both places before choosing. Never substitute a newer
// base under that choice. The server can still reject a concurrent move.
func (c *Client) ResolveDownload(id, choice string) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.Offline() || c.stale.Load() || c.Closed() {
		return onlineOnly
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
	if !ok || s.Books[id].Book.Generation != b.Generation {
		disk.Unlock()
		return conflict
	}
	if choice == "server" {
		delete(s.Pending, id)
		err := s.save()
		if err != nil {
			s.Pending[id] = p
		}
		disk.Unlock()
		if err == nil {
			return c.reloadAfterSave()
		}
		return err
	}
	if choice != "device" && choice != "retry" || (p.Request != "") != (choice == "retry") {
		disk.Unlock()
		return conflict
	}
	if p.Request == "" {
		p.Request = reconciliation(b, mate, p.Device)
		s.Pending[id] = p
		if err := s.save(); err != nil {
			p.Request = ""
			s.Pending[id] = p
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
		return errors.New("The save is unconfirmed. Check the server place or retry this exact save.")
	}
	disk.Lock()
	if !s.owns() {
		disk.Unlock()
		return locked
	}
	if err == conflict {
		p.Request = ""
		s.Pending[id] = p
	} else {
		delete(s.Pending, id)
		// Only this exact receipt can advance the other pending edit's base.
		if other, ok := s.Pending[mate.ID]; ok && other.Pair == b.ID && other.OtherBase == b.Place.Revision && other.Request == "" {
			other.OtherBase = result.Revision
			s.Pending[mate.ID] = other
		}
	}
	writeErr := s.save()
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
