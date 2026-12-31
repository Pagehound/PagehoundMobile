package mobile

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// A book can have several files: an ebook and its audiobook, other EPUBs that
// hold the same text, and identical files in another library. They show as one
// book. Each keeps its own place, marks, rating, downloads and companion.

// Pagehound can repeat an ID or change the order. Keep one form, in a slice of
// its own, so a copied row never changes under a reader.
func cleanCopies(ids []string) []string {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Name each edition's book by the smallest ID in it. Links go both ways and
// through each other, whatever a filter shows. This only reads.
func (s *library) works() map[string]string {
	root := make([]int, len(s.Items))
	for i := range root {
		root[i] = i
	}
	find := func(i int) int {
		for root[i] != i {
			root[i] = root[root[i]]
			i = root[i]
		}
		return i
	}
	join := func(a, b int) {
		a, b = find(a), find(b)
		if s.Items[b].ID < s.Items[a].ID {
			a, b = b, a
		}
		root[b] = a
	}
	files := map[[2]string]int{}
	for i := range s.Items {
		b := &s.Items[i]
		if s.browseCompanion(b) != nil {
			join(i, s.byID[b.Pair])
		}
		if b.Kind == "epub" {
			for _, id := range b.Copies {
				if j, ok := s.byID[id]; ok && s.Items[j].Kind == "epub" {
					join(i, j)
				}
			}
		}
		if s.PrivateLibrariesV1 && b.Generation != "" {
			key := [2]string{b.Kind, b.Generation}
			if j, ok := files[key]; ok {
				join(i, j)
			} else {
				files[key] = i
			}
		}
	}
	work := make(map[string]string, len(s.Items))
	for i := range s.Items {
		work[s.Items[i].ID] = s.Items[find(i)].ID
	}
	return work
}

// An ebook with its own companion, or a single edition.
type unit struct{ book, mate *edition }

func (u unit) editions() []*edition {
	if u.mate == nil {
		return []*edition{u.book}
	}
	return []*edition{u.book, u.mate}
}
func (s *library) unit(b *edition) unit {
	mate := s.browseCompanion(b)
	if mate != nil && b.Kind == "audio" {
		return unit{mate, b}
	}
	return unit{b, mate}
}

func (p place) active() bool {
	return !p.Finished && (p.Seconds > 0 || p.Paragraph > 0 || p.Spine != nil && *p.Spine > 0)
}

// Which files stand for the book. Continue follows what the reader opened.
func leads(a, b unit, continuing bool) int {
	yes := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	latest := func(u unit, unfinished bool) (at int64) {
		if unfinished {
			at = -1
		}
		for _, ed := range u.editions() {
			if !unfinished || ed.Place.active() {
				at = max(at, ed.Place.Updated)
			}
		}
		return at
	}
	saved := func(u unit) bool { return u.book.Stored || u.mate != nil && u.mate.Stored }
	if continuing {
		if order := cmp.Compare(latest(b, true), latest(a, true)); order != 0 {
			return order
		}
	}
	return cmp.Or(
		cmp.Compare(yes(saved(b)), yes(saved(a))), // offline only
		cmp.Compare(yes(b.mate != nil), yes(a.mate != nil)),
		cmp.Compare(latest(b, false), latest(a, false)),
		cmp.Compare(yes(b.book.Visibility == "private"), yes(a.book.Visibility == "private")),
		cmp.Compare(yes(b.book.Kind == "epub"), yes(a.book.Kind == "epub")),
		strings.Compare(a.book.ID, b.book.ID))
}

// Every book that is visible here, as units with the leading one first.
func (s *library) grouped(continuing bool) [][]unit {
	work := s.work
	if work == nil {
		work = s.works()
	}
	var books [][]unit
	at := map[string]int{}
	for i := range s.Items {
		u := s.unit(&s.Items[i])
		if u.book != &s.Items[i] {
			continue // listed with its ebook
		}
		key := work[u.book.ID]
		n, ok := at[key]
		if !ok {
			n = len(books)
			at[key], books = n, append(books, nil)
		}
		books[n] = append(books[n], u)
	}
	for _, units := range books {
		slices.SortFunc(units, func(a, b unit) int { return leads(a, b, continuing) })
	}
	return books
}

// Cars list recordings, not books. Of identical files offer the one that
// Continue would, and offline only what is on this device.
func (s *library) selectRecordings(offline bool) {
	s.RecordingIDs = []string{}
	chosen := map[string]int{}
	for i := range s.Items {
		b := &s.Items[i]
		if b.Kind != "audio" || offline && !b.Stored {
			continue
		}
		if s.PrivateLibrariesV1 && b.Generation != "" {
			if n, ok := chosen[b.Generation]; ok {
				if old := s.find(s.RecordingIDs[n]); recordingBefore(s, b, old) {
					s.RecordingIDs[n] = b.ID
				}
				continue
			}
			chosen[b.Generation] = len(s.RecordingIDs)
		}
		s.RecordingIDs = append(s.RecordingIDs, b.ID)
	}
}

// The recording's own place counts, not its ebook's.
func recordingBefore(s *library, a, b *edition) bool {
	latest := func(ed *edition) int64 {
		if ed.Place.active() {
			return ed.Place.Updated
		}
		return -1
	}
	return cmp.Or(cmp.Compare(latest(b), latest(a)), leads(s.unit(a), s.unit(b), false)) < 0
}

type editionRow struct{ ID, Format, Detail string }

// Editions lists every file of a book for its page, the opened one and its
// companion first. It is empty if they are all there are. A filter doesn't
// hide any, so each file can always be opened.
func (c *Client) Editions(id string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	rows := []editionRow{}
	if c.AccessChanged() {
		return encode(rows)
	}
	s := c.displayed()
	page := s.find(id)
	if page == nil {
		return encode(rows)
	}
	mate := s.browseCompanion(page)
	list := []*edition{page}
	if mate != nil {
		list = append(list, mate)
	}
	shown := len(list)
	for _, units := range s.grouped(false) {
		var all []*edition
		for _, u := range units {
			all = append(all, u.editions()...)
		}
		if slices.Contains(all, page) {
			for _, ed := range all {
				if ed != page && ed != mate {
					list = append(list, ed)
				}
			}
		}
	}
	if len(list) == shown {
		return encode(rows)
	}
	libraries := map[string]bool{}
	for _, ed := range list {
		libraries[ed.Library] = true
	}
	for _, ed := range list {
		row := editionRow{ID: ed.ID, Format: "Ebook"}
		var parts []string
		if fold(ed.Title) != fold(page.Title) {
			parts = append(parts, ed.Title)
		}
		if ed.Kind == "audio" {
			row.Format = "Audiobook"
			if len(ed.Narrators) > 0 {
				parts = append(parts, strings.Join(ed.Narrators, ", "))
			}
			if !ed.Place.Finished && !ed.Place.active() {
				parts = append(parts, clock(ed.duration()))
			}
		} else {
			if s.browseCompanion(ed) != nil {
				parts = append(parts, "With audiobook")
			}
			parts = append(parts, fileSize(bytesOf(*ed)))
		}
		if len(libraries) > 1 {
			parts = append(parts, s.libraryName(ed))
		}
		if ed.Place.Finished {
			parts = append(parts, "Finished")
		} else if ed.Place.active() {
			where := clock(ed.duration()-ed.Place.Seconds) + " left"
			if ed.Kind == "epub" {
				where = "In progress"
				if ed.Place.Spine != nil {
					where = fmt.Sprintf("Section %d", *ed.Place.Spine+1)
				}
			}
			parts = append(parts, where)
		}
		if ed.Stored {
			parts = append(parts, "On this device")
		}
		row.Detail = strings.Join(parts, " · ")
		rows = append(rows, row)
	}
	return encode(rows)
}

func (s *library) libraryName(b *edition) string {
	if b.Visibility == "private" {
		return "Private"
	}
	for _, d := range s.Libraries {
		if d.ID == b.Library && d.Name != "" {
			return d.Name
		}
	}
	return "Shared"
}

// The same form as both apps.
func clock(seconds float64) string {
	n := int(max(0, seconds))
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

func fileSize(n int64) string {
	if n < 1_000_000 {
		return fmt.Sprintf("%d KB", max(1, (n+500)/1000))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}
