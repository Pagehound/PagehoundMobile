package mobile

import "slices"

type shelfRow struct {
	Kind, Group, Name, Heading string
	Books                      []tile
}

// Related uses the same membership, pairing and ordering as the selected
// directory. In offline mode the entire catalog consists of completed saves.
func (c *Client) Related(id string) string {
	return c.RelatedScoped(id, "", "")
}
func (c *Client) RelatedScoped(id, branch, scope string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.AccessChanged() {
		return "[]"
	}
	shelf := c.displayed()
	s := shelf.project(branch, scope)
	b := s.find(id)
	if b == nil {
		return "[]"
	}
	work := s.work
	if work == nil {
		work = s.works()
	}
	// This page's own files first, then the others.
	own := s.unit(b).editions()
	editions := slices.Clone(own)
	for i := range s.Items {
		if ed := &s.Items[i]; work[ed.ID] == work[id] && !slices.Contains(own, ed) {
			editions = append(editions, ed)
		}
	}
	seen := map[string]bool{work[id]: true}
	rows := []shelfRow{}
	var series, authors, genres []shelfRow
	for _, ed := range editions {
		for _, v := range ed.SeriesList {
			series = append(series, shelfRow{Kind: "Series", Group: v.key(), Name: v.Name, Heading: "More in " + v.Name})
		}
		for _, v := range ed.Contributors {
			authors = append(authors, shelfRow{Kind: "Authors", Group: v.key(), Name: v.Name, Heading: "More by " + v.Name})
		}
		for _, v := range ed.Genres {
			genres = append(genres, shelfRow{Kind: "Genres", Group: fold(v), Name: v, Heading: "More in " + v})
		}
	}
	// Bound the work for anthologies with very long contributor lists.
	for _, choices := range [][]shelfRow{series, authors, genres, {{Kind: "Books", Heading: "From your library"}}} {
		tried := map[string]bool{}
		for _, r := range choices {
			if len(rows) == 2 || (r.Kind == "Books" && len(rows) > 0) || len(tried) == 2 {
				break
			}
			if tried[r.Group] || (r.Kind != "Books" && fold(r.Name) == "") {
				continue
			}
			tried[r.Group] = true
			books := s.browse(r.Kind, r.Group, "", "", "", "", "")
			if r.Kind == "Series" {
				// Start just after the current volume, then wrap to earlier books.
				if at := slices.IndexFunc(books, func(t tile) bool { return work[t.ID] == work[id] }); at >= 0 {
					books = slices.Concat(books[at+1:], books[:at])
				}
			}
			for _, t := range books {
				if seen[work[t.ID]] {
					continue
				}
				seen[work[t.ID]] = true
				r.Books = append(r.Books, t)
				if len(r.Books) == 12 {
					break
				}
			}
			if len(r.Books) > 0 {
				rows = append(rows, r)
				break
			}
		}
	}
	return encode(rows)
}

// NarrationHelp gives the reader a next step without starting ordinary reading
// or silently moving a place when narration is unavailable.
func (c *Client) NarrationHelp(id string) string {
	if c.CanFollow(id) {
		return ""
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	e := c.shelf.find(id)
	if e == nil || !c.shelf.Download {
		return "Reading requires download permission."
	}
	a := c.shelf.find(e.Pair)
	if a == nil {
		return "This book needs a matching audiobook."
	}
	if !e.unheld(*a) {
		return "Resolve the saved places before starting Read Along."
	}
	if e.Place.Finished || a.Place.Finished {
		return "Mark both editions as unfinished to use Read Along."
	}
	if a.duration() <= 15 {
		return "This recording is too short for Read Along."
	}
	if c.Offline() {
		return "Sign in to check the reading mode and download Read Along timing for both editions."
	}
	if e.MapID == "" {
		if !c.shelf.Analyze && (e.Visibility == "private" || a.Visibility == "private") && e.Analysis == nil {
			return "You need analysis permission to match a private edition for Read Along."
		}
		return "Pagehound needs to match the ebook and audiobook before you can use Read Along."
	}
	if e.Follow == "apart" || a.Follow == "apart" {
		return "Choose Ask me or Keep together to use Read Along."
	}
	return "Refresh the library to check the match between editions."
}
