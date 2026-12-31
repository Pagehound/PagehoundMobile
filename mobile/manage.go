package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// All operations below share the write serializer. A rejected independent edit
// must never prevent saving the active audio or text position.
func (c *Client) reject(key string) {
	if c.rejected == nil {
		c.rejected = map[string]bool{}
	}
	c.rejected[key] = true
}
func (c *Client) submit(f fields) (receipt, error) {
	return c.sendChange(f, false)
}

// Only a direct observation can be deferred to a downloaded edition.
// Manual resets, finishes and restores must block on an uncertain receipt.
func (c *Client) sendChange(f fields, observation bool) (receipt, error) {
	var result receipt
	kind := f["kind"].(string)
	id := f["item"].(string)
	position := kind == "place" || kind == "progress" || kind == "resolve" || kind == "join" || kind == "separate"
	if strings.Contains(strings.ToLower(kind), "bookmark") {
		kind = "marks"
	}
	key := kind + "/" + id
	if c.Closed() {
		return result, expired
	}
	if c.stale.Load() || c.rejected[key] {
		return result, conflict
	}
	if f["id"] == nil {
		f["id"] = uuid()
	}
	body := encode(f)
	var r *Reply
	var err error
	through := c.useSnapshot()
	for range 2 {
		r, err = c.request("/v1/change", body, "", "", 128<<10)
		if err != offline {
			break
		}
	}
	if err == nil {
		var header struct{ Revision *int64 }
		if json.Unmarshal(r.Data, &header) == nil && header.Revision != nil && *header.Revision >= 0 && json.Unmarshal(r.Data, &result) == nil {
			c.creditUse(through)
			return result, nil
		}
		err = invalid
	}
	if err == offline && observation && kind == "place" {
		return result, offline
	}
	if err != expired {
		if position {
			c.stale.Store(true)
		} else {
			c.reject(key)
		}
	}
	if err == offline {
		return result, errors.New("Couldn’t confirm the save. Refresh to check your changes.")
	}
	return result, err
}

// Manage only accepts the fields relevant to each action. base is captured
// when the form opens, never silently promoted to the latest edit revision.
func (c *Client) Manage(action, id, value, extra string, base int64) error {
	return c.ManageScoped(action, id, value, extra, base, "", "")
}

// The edition picker and collection mutation must consider exactly the
// same visible references. An excluded companion keeps its membership.
func (c *Client) ManageScoped(action, id, value, extra string, base int64, branch, scope string) error {
	if c.Offline() {
		return onlineOnly
	}
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.Closed() {
		return expired
	}
	if c.stale.Load() {
		return conflict
	}
	c.mu.RLock()
	s := c.shelf
	if action == "add" || action == "remove" {
		s.work = s.works() // under the lock, since a delta can link files
	}
	c.mu.RUnlock()
	switch action {
	case "create", "rename", "delete", "add", "remove":
		return c.collection(s, action, id, value, extra, base, branch, scope)
	case "finishPreference":
		if s.FinishRevision != base {
			return conflict
		}
		result, err := c.submit(fields{"kind": action, "item": c.sessionInfo().UserID, "base": base, "markRead": value == "true"})
		if err != nil {
			return err
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.Closed() {
			return expired
		}
		c.shelf.MarkRead = value == "true"
		c.shelf.FinishRevision = result.Revision
		c.touched()
		return nil
	}
	b, ok := c.item(id)
	if !ok {
		return missing
	}
	f := fields{"item": id, "generation": b.Generation, "kind": action, "base": base}
	switch action {
	case "metadata":
		if !s.Metadata {
			return denied
		}
		if s.PrivateLibrariesV1 {
			f["audienceRevision"] = b.AudienceRevision
		}
		if base != b.MetadataRevision {
			return conflict
		}
		var changes map[string]string
		if json.Unmarshal([]byte(value), &changes) != nil {
			return invalid
		}
		for key, v := range changes {
			switch key {
			case "title", "author", "series", "number", "description":
				v = strings.TrimSpace(v)
				if key == "title" && v == "" || key == "description" && len(v) > 64000 || key != "description" && len(v) > 4096 || key == "number" && len(v) > 128 {
					return errors.New("Check the title and length of the edited fields.")
				}
				f[key] = v
			case "genres":
				names := []string{}
				for _, g := range strings.Split(v, ",") {
					if name := strings.TrimSpace(g); name != "" {
						if len(name) > 256 || len(names) == 256 {
							return errors.New("Use shorter genre names.")
						}
						names = append(names, name)
					}
				}
				f[key] = names
			default:
				return invalid
			}
		}
		if len(changes) == 0 {
			return nil
		}
		if _, err := c.submit(f); err != nil {
			return err
		}
		var fresh edition
		if err := c.get("/v1/items/"+id, 8<<20, &fresh); err != nil || fresh.Generation != b.Generation || fresh.ID != id || fresh.MetadataRevision <= base || s.PrivateLibrariesV1 && fresh.AudienceRevision != b.AudienceRevision {
			c.reject("metadata/" + id)
			return conflict
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		row := c.shelf.find(id)
		if row == nil {
			return expired
		}
		row.Title, row.Author, row.Series, row.Number, row.Description = fresh.Title, fresh.Author, fresh.Series, fresh.Number, fresh.Description
		row.Contributors, row.Genres, row.SeriesList, row.MetadataRevision = fresh.Contributors, fresh.Genres, fresh.SeriesList, fresh.MetadataRevision
		if len(row.SeriesList) == 0 && row.Series != "" {
			row.SeriesList = []series{{Name: row.Series, Number: row.Number}}
		}
		if len(row.Contributors) == 0 && row.Author != "" {
			row.Contributors = []person{{Name: row.Author}}
		}
		c.touched()
		return nil
	case "bookmarkNote", "removeBookmark", "restoreBookmark":
		if !s.BookmarkNotes {
			return denied
		}
		if base != b.BookmarksRevision {
			return conflict
		}
		index := slices.IndexFunc(b.Bookmarks, func(m mark) bool { return m.ID == value })
		if action == "restoreBookmark" {
			if b.Removed == nil || b.Removed.Mark.ID != value || b.Removed.Revision != base || b.Removed.Until < time.Now().UnixMilli() {
				return errors.New("The time to undo has passed.")
			}
		} else if index < 0 {
			return missing
		}
		if len(extra) > 300 {
			return errors.New("Shorten the note to 300 bytes or less.")
		}
		f["bookmark"] = value
		f["label"] = strings.TrimSpace(extra)
		r, err := c.submit(f)
		if err != nil {
			return err
		}
		if r.Bookmark != value || r.Revision <= base {
			c.reject("marks/" + id)
			return conflict
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		row := c.shelf.find(id)
		if row == nil {
			return expired
		}
		row.BookmarksRevision = r.Revision
		row.Removed = nil
		row.Bookmarks = slices.Clone(row.Bookmarks) // a save may be reading them
		c.touched()
		switch action {
		case "bookmarkNote":
			row.Bookmarks[index].Label = strings.TrimSpace(extra)
		case "removeBookmark":
			row.Removed = &removed{b.Bookmarks[index], r.UndoUntil, r.Revision}
			row.Bookmarks = slices.Delete(row.Bookmarks, index, index+1)
		case "restoreBookmark":
			row.Bookmarks = append(row.Bookmarks, b.Removed.Mark)
		}
		return nil
	case "keep", "accept", "return", "reset", "finish", "unfinished", "finishBoth", "resetBoth":
		if c.hasPending(id) || c.hasPending(b.Pair) {
			return reviewPlaces
		}
		// A paired legacy reset must be the explicitly confirmed "both"
		// operation. Never widen the user's single-edition choice.
		if action == "reset" && b.Pair != "" {
			return conflict
		}
		// The player has been drained before this call. Use its confirmed receipt.
		f["base"] = b.Place.Revision
		f["pairRevision"] = b.PairRevision
		f["followRevision"] = b.FollowRevision
		f["mapId"] = ""
		mate, _ := c.item(b.Pair)
		if mate.ID != "" {
			f["otherGeneration"] = mate.Generation
			f["otherBase"] = mate.Place.Revision
		}
		f["kind"] = "place"
		switch action {
		case "keep", "accept":
			if len(b.Held) == 0 || b.Held[0].ID != value || b.Held[0].Revision != base {
				return conflict
			}
			f["kind"] = "resolve"
			f["choice"] = action
			f["held"] = value
			f["heldRevision"] = base
		case "return":
			if b.Previous == nil || b.Previous.Place.Revision != base {
				return conflict
			}
			f["action"] = "restore"
			f["mapId"] = b.MapID
			f["previousRevision"] = base
		default:
			if strings.HasSuffix(action, "Both") {
				if mate.ID == "" || mate.Pair != b.ID || mate.Kind == b.Kind || !b.unheld(mate) {
					return conflict
				}
				f["action"] = strings.TrimSuffix(action, "Both")
			}
			reset := strings.HasPrefix(action, "reset")
			finish := strings.HasPrefix(action, "finish")
			f["finished"] = finish
			if b.Kind == "audio" {
				f["seconds"] = b.Place.Seconds
				if finish {
					f["seconds"] = b.duration()
					if action == "finish" && mate.ID != "" && b.unheld(mate) {
						f["mapId"] = b.MapID
					}
				} else if reset {
					f["seconds"] = 0
				}
			} else {
				if !s.Download {
					return denied
				}
				if b.Place.Spine == nil && !reset {
					return errors.New("This place is outside the linear reading order.")
				}
				if reset {
					f["spine"] = 0
					f["paragraph"] = 0
				} else {
					f["spine"] = *b.Place.Spine
					f["paragraph"] = b.Place.Paragraph
					f["anchor"] = b.Place.Anchor
				}
			}
			if reset {
				f["anchor"] = fields{"reset": true, "generation": b.Generation}
			}
		}
		if _, err := c.submit(f); err != nil {
			return err
		}
		return c.reloadAfterSave()
	}
	return invalid
}

func (c *Client) collection(s library, action, id, value, member string, base int64, branch, scope string) error {
	i := slices.IndexFunc(s.Collections, func(v collection) bool { return v.ID == id })
	name := strings.TrimSpace(value)
	if (action == "rename" || action == "create") && (name == "" || len(name) > 300) {
		return errors.New("Enter a collection name of up to 300 bytes.")
	}
	v := collection{}
	if action == "create" {
		id = uuid()
		v.ID = id
	} else {
		if i < 0 || s.Collections[i].Shared {
			return denied
		}
		v = s.Collections[i]
		if v.Revision != base {
			return conflict
		}
	}
	steps := []string{""}
	if action == "add" || action == "remove" || action == "create" && member != "" {
		book := s.find(member)
		if book == nil || !book.inScope(branch, scope) {
			return missing
		}
		present := []string{}
		// Any file of the book counts, starting with this one and its companion.
		keys := []string{book.ID, book.Pair}
		for i := range s.Items {
			if key := s.Items[i].ID; s.work != nil && s.work[key] == s.work[book.ID] && !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
		for _, key := range keys {
			if row := s.find(key); row != nil && row.inScope(branch, scope) && slices.Contains(v.Items, key) {
				present = append(present, key)
			}
		}
		switch action {
		case "remove":
			if len(present) == 0 {
				return conflict
			}
			steps = present
		case "add":
			if len(present) != 0 {
				return conflict
			}
			steps = []string{member}
		case "create":
			steps = append(steps, member)
		}
	}
	for j, key := range steps {
		op := action
		if j > 0 && action == "create" {
			op = "add"
		}
		r, err := c.submit(fields{"kind": "collection", "item": id, "action": op, "name": name, "base": v.Revision, "generation": fmt.Sprint(c.sessionInfo().Generation), "member": key})
		if err != nil {
			if j > 0 {
				return errors.New("Only part of the collection change was saved. Refresh before continuing.")
			}
			if err == conflict {
				return errors.New("That name is taken or the collection changed. Refresh and try again.")
			}
			return err
		}
		v.Revision = r.Revision
		switch op {
		case "create", "rename":
			v.Name = name
		case "add":
			v.Items = append(slices.Clone(v.Items), key)
		case "remove":
			v.Items = slices.DeleteFunc(slices.Clone(v.Items), func(x string) bool { return x == key })
		}
		c.mu.Lock()
		if c.Closed() {
			c.mu.Unlock()
			return expired
		}
		switch op {
		case "create":
			i = len(c.shelf.Collections)
			c.shelf.Collections = append(c.shelf.Collections, v)
		case "delete":
			c.shelf.Collections = slices.Delete(c.shelf.Collections, i, i+1)
		default:
			c.shelf.Collections[i] = v
		}
		c.touched()
		c.mu.Unlock()
	}
	return nil
}
