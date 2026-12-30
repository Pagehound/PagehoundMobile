package mobile

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"
)

var reviewPlaces = errors.New("Review saved places in Downloads before continuing online.")

// A progress edit is never a playhead observation. In particular, omitting
// both, substituting coordinates or sending it as a legacy place command
// would change which editions are affected.
func progressFields(id, action string, both bool, b, mate edition) fields {
	f := fields{"id": id, "kind": "progress", "item": b.ID, "generation": b.Generation,
		"pairRevision": b.PairRevision, "base": b.Place.Revision, "action": action, "both": both}
	if mate.ID != "" {
		f["other"] = mate.ID
		f["otherGeneration"] = mate.Generation
		f["otherBase"] = mate.Place.Revision
	}
	return f
}

func progressAllowed(b, mate edition, action string, both, download bool) error {
	switch action {
	case "finish", "unfinished", "reset":
	default:
		return invalid
	}
	if b.Pair != mate.ID || mate.ID != "" && (mate.Pair != b.ID || mate.Kind == b.Kind) ||
		both && mate.ID == "" || !b.unheld(mate) {
		return conflict
	}
	if !b.ProgressActionsV1 || mate.ID != "" && !mate.ProgressActionsV1 {
		return upgrade
	}
	if !download && (b.Kind == "epub" || both) {
		return denied
	}
	return nil
}

// Progress is called after pausing and draining the affected player. The
// confirmation must still name the same editions and the post-drain bases.
func (c *Client) Progress(id, action string, both bool, generation string, pairRevision, base, otherBase int64, otherGeneration string) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.Closed() {
		return expired
	}
	if c.stale.Load() || c.AccessChanged() {
		return conflict
	}
	b, ok := c.item(id)
	mate, _ := c.item(b.Pair)
	if !ok || generation == "" || generation != b.Generation || b.PairRevision != pairRevision ||
		base != b.Place.Revision || otherBase != mate.Place.Revision || otherGeneration != mate.Generation ||
		base < 0 || otherBase < 0 || pairRevision < 0 || c.FailedPlace(id) || c.FailedPlace(b.Pair) {
		return conflict
	}
	c.mu.RLock()
	download := c.shelf.Download
	c.mu.RUnlock()
	if err := progressAllowed(b, mate, action, both, download); err != nil {
		return err
	}
	if c.Offline() {
		return c.queueProgress(b, mate, action, both)
	}
	if c.hasPending(id) || c.hasPending(b.Pair) {
		return reviewPlaces
	}
	r, err := c.submit(progressFields(uuid(), action, both, b, mate))
	if err != nil {
		return err
	}
	if !r.validProgress(action, both, b, mate) {
		c.stale.Store(true)
		return invalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Closed() {
		return expired
	}
	if c.AccessChanged() {
		return conflict
	}
	row, other := c.shelf.find(id), c.shelf.find(b.Pair)
	c.applyPlaces(row, other, r, true)
	return c.rememberConfirmed(row, other)
}

func progressTarget(b edition, action string) place {
	p := b.Place
	if action == "reset" {
		p = place{Revision: p.Revision}
		if b.Kind == "epub" {
			p.Spine = new(int)
		}
		p.Anchor = json.RawMessage(encode(fields{"reset": true, "generation": b.Generation}))
	} else if p.Finished != (action == "finish") {
		p.Finished = action == "finish"
		p.Manual = p.Finished
	} else {
		return p
	}
	p.Updated = time.Now().UnixMilli()
	return p
}

func sameAnchor(a, b json.RawMessage) bool {
	// A catalog, receipt and compacted download manifest can differ in JSON
	// formatting. Never decode a large integral anchor through float64.
	normalize := func(raw json.RawMessage) string {
		var value any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		_ = d.Decode(&value)
		return encode(value)
	}
	return bytes.Equal(a, b) || normalize(a) == normalize(b)
}

func matchesProgress(b edition, action string, p *place, revision int64) bool {
	if p == nil || p.Revision != revision || revision < b.Place.Revision {
		return false
	}
	want := progressTarget(b, action)
	if revision == b.Place.Revision && (action == "reset" || want.Finished != b.Place.Finished) {
		return false
	}
	if action == "reset" && sameAnchor(p.Anchor, nil) {
		want.Anchor = nil
	}
	return samePosition(b.Kind, *p, want)
}

func samePosition(kind string, p, want place) bool {
	if p.Finished != want.Finished || p.Manual != want.Manual || p.Paragraph != want.Paragraph || p.Seconds != want.Seconds {
		return false
	}
	if kind == "epub" && ((p.Spine == nil) != (want.Spine == nil) || p.Spine != nil && *p.Spine != *want.Spine) {
		return false
	}
	return sameAnchor(p.Anchor, want.Anchor)
}

func (r receipt) validObservation(b, mate edition) bool {
	if r.Place == nil || r.Place.Revision < b.Place.Revision {
		return false
	}
	// Legacy receipts can omit the companion revision. A modern server
	// acknowledges both revisions and clears manual status on a fresh save.
	if !b.ProgressActionsV1 {
		return true
	}
	if r.Place.Manual || r.Place.Revision != r.Revision {
		return false
	}
	if r.OtherPlace == nil {
		return r.OtherRevision == 0
	}
	return mate.ID != "" && r.OtherRevision == r.OtherPlace.Revision && r.OtherRevision >= mate.Place.Revision
}

func (r receipt) validProgress(action string, both bool, b, mate edition) bool {
	if !matchesProgress(b, action, r.Place, r.Revision) || action == "reset" && r.Tied {
		return false
	}
	// The server omits an unchanged companion, including an edition that
	// was already naturally finished before a "finish both" command.
	if r.OtherPlace == nil {
		return r.OtherRevision == 0 && (!both || action != "reset" && mate.Place.Finished == (action == "finish"))
	}
	return both && matchesProgress(mate, action, r.OtherPlace, r.OtherRevision)
}

// Caller holds mu and writes. A manual status change invalidates observations
// queued by the old player even if the playhead itself did not move.
func (c *Client) applyPlaces(row, other *edition, result receipt, manual bool) {
	row.Place = *result.Place
	row.Previous = result.Previous
	row.Tied = result.Tied
	if manual && row.Kind == "audio" {
		c.timeline++
		row.Timeline = c.timeline
	}
	if other != nil {
		other.Tied = result.Tied
		other.Previous = result.OtherPrevious
		if result.OtherPlace != nil {
			other.Place = *result.OtherPlace
			if other.Kind == "audio" {
				c.timeline++
				other.Timeline = c.timeline
			}
		}
	}
}
