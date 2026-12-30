package mobile

import (
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type tile struct {
	ID, Name, Number, Status, RecentID string
	HasEbook, HasAudio                 bool
	Covers                             []string
	Count                              int
	Shared                             bool
	Revision                           int64
	added, recent                      int64
	title, author                      string
	rank                               int
}

func fold(s string) string { return cases.Fold().String(norm.NFC.String(strings.TrimSpace(s))) }
func sequence(s string) float64 {
	if n, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && !math.IsNaN(n) {
		return n
	}
	return math.Inf(1)
}
func (s series) key() string {
	if s.ID != "" {
		return s.ID
	}
	return "name:" + fold(s.Name)
}
func (a person) key() string {
	if a.ID != "" {
		return a.ID
	}
	return "name:" + a.Name
}

// Browse projects a complete snapshot. A work is a reciprocal pair or a single edition.
// Group rows and their destination filters use exactly the same membership rules.
func (c *Client) Browse(kind, group, search, format, state, order, branch string) string {
	return c.BrowseScoped(kind, group, search, format, state, order, branch, "")
}
func (c *Client) BrowseScoped(kind, group, search, format, state, order, branch, scope string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.AccessChanged() {
		return "[]"
	}
	s, _ := c.shelf.project(branch, scope)
	return encode(s.browse(kind, group, search, format, state, order, ""))
}

// A saved copy can outlive its companion or a pairing change. Group editions
// only when they still point to each other in the projected catalog.
func (s *library) browseCompanion(b *edition) *edition {
	pair := s.find(b.Pair)
	if pair == nil || pair.Pair != b.ID || pair.Kind == b.Kind {
		return nil
	}
	return pair
}

func (s *library) browse(kind, group, search, format, state, order, branch string) []tile {
	needle := fold(search)
	if kind == "Genres" {
		group = fold(group)
	}
	if name, ok := strings.CutPrefix(group, "name:"); ok && kind == "Series" {
		group = "name:" + fold(name)
	}
	covers := map[string][]tile{}
	groups := map[string]*tile{}
	members := map[string][]*collection{}
	ranks := map[[2]string]int{}
	authors := map[string][]string{}
	seen := map[string]bool{}
	directory := group != "" || kind != "Books"
	for i := range s.Collections {
		v := &s.Collections[i]
		if kind == "Collections" {
			groups[v.ID] = &tile{ID: v.ID, Name: v.Name, Shared: v.Shared, Revision: v.Revision}
		}
		for index, id := range v.Items {
			members[id] = append(members[id], v)
			if v.Shared {
				ranks[[2]string{v.ID, id}] = index + 1
			}
		}
	}
	if kind == "Authors" {
		for _, b := range s.Items {
			for _, a := range b.Contributors {
				if !seen[a.key()] && a.Name != "" {
					seen[a.key()] = true
					authors[a.Name] = append(authors[a.Name], a.key())
				}
			}
		}
	}
	out := []tile{}
	for i := range s.Items {
		b := &s.Items[i]
		pair := s.browseCompanion(b)
		if b.Kind == "audio" && pair != nil {
			continue
		}
		if format == "missing_epub" || format == "missing_audio" {
			if pair != nil || format == "missing_"+b.Kind {
				continue
			}
		} else if pair == nil && format != "" && format != b.Kind {
			continue
		}
		if branch != "" && b.Library != branch && (pair == nil || pair.Library != branch) {
			continue
		}
		row := tile{ID: b.ID, Name: b.Title, title: fold(b.Title), author: fold(b.Author), Status: "Not started"}
		matched := map[string]tile{}
		match := needle == ""
		var lastOpened int64
		current, finished := false, false
		add := func(id, name, number string) {
			if _, ok := matched[id]; name == "" || ok {
				return
			}
			matched[id] = tile{Number: number}
			if groups[id] == nil {
				groups[id] = &tile{ID: id, Name: name}
			}
		}
		for _, ed := range []*edition{b, pair} {
			if ed == nil {
				continue
			}
			row.HasEbook = row.HasEbook || ed.Kind == "epub"
			row.HasAudio = row.HasAudio || ed.Kind == "audio"
			p := ed.Place
			lastOpened = max(lastOpened, p.Updated)
			active := !p.Finished && (p.Seconds > 0 || p.Paragraph > 0 || p.Spine != nil && *p.Spine > 0)
			if active && (!current || p.Updated > row.recent) {
				row.RecentID = ed.ID
				row.recent = p.Updated
			}
			current = current || active
			finished = finished || p.Finished
			row.added = max(row.added, ed.Added)
			test := func(v string) {
				if !match && strings.Contains(fold(v), needle) {
					match = true
				}
			}
			for _, v := range []string{ed.Title, ed.Subtitle, ed.Author, ed.ISBN, ed.ASIN, ed.Publisher} {
				test(v)
			}
			for _, list := range [][]string{ed.Tags, ed.Narrators} {
				for _, v := range list {
					test(v)
				}
			}
			for _, v := range ed.SeriesList {
				test(v.Name)
				if kind == "Series" {
					add(v.key(), v.Name, v.Number)
				}
			}
			for _, a := range ed.Contributors {
				test(a.Name)
				if kind == "Authors" {
					for _, id := range authors[a.Name] {
						add(id, a.Name, "")
					}
				}
			}
			for _, g := range ed.Genres {
				test(g)
				if kind == "Genres" {
					add(fold(g), strings.TrimSpace(g), "")
				}
			}
			for _, v := range members[ed.ID] {
				test(v.Name)
				if kind == "Collections" {
					add(v.ID, v.Name, "")
					entry := matched[v.ID]
					if n := ranks[[2]string{v.ID, ed.ID}]; n > 0 && (entry.rank == 0 || n < entry.rank) {
						entry.rank = n
						matched[v.ID] = entry
					}
				}
			}
		}
		// Home follows the last unfinished edition. Library categorizes a
		// work once, even if only one of its two editions is finished.
		if state != "continue" {
			row.recent = lastOpened
		}
		switch {
		case finished:
			row.Status = "Finished"
		case current:
			row.Status = "In progress"
		}
		if !match || state == "continue" && !current || state == "current" && (!current || finished) ||
			state == "finished" && !finished || state == "new" && (current || finished) {
			continue
		}
		member, ok := matched[group]
		if group != "" && !ok {
			continue
		}
		if directory && group == "" {
			for k, entry := range matched {
				groups[k].Count++
				// Keep only the first three in the destination's default order.
				entry.ID, entry.title = b.ID, row.title
				front := covers[k]
				i := sort.Search(len(front), func(i int) bool { return before(entry, front[i], kind, "") })
				if i < 3 {
					front = slices.Insert(front, i, entry)
					covers[k] = front[:min(3, len(front))]
				}
			}
		} else {
			row.Number, row.rank = member.Number, member.rank
			out = append(out, row)
		}
	}
	if directory && group == "" {
		for _, g := range groups {
			if g.Count > 0 || kind == "Collections" && format == "" && state == "" && branch == "" && strings.Contains(fold(g.Name), needle) {
				g.title = fold(g.Name)
				for _, entry := range covers[g.ID] {
					g.Covers = append(g.Covers, entry.ID)
				}
				out = append(out, *g)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return before(out[i], out[j], kind, order)
	})
	return out
}
func before(a, b tile, kind, order string) bool {
	switch order {
	case "author":
		if a.author != b.author {
			return a.author < b.author
		}
	case "recent":
		if a.recent != b.recent {
			return a.recent > b.recent
		}
	case "added":
		if a.added != b.added {
			return a.added > b.added
		}
	case "":
		if kind == "Series" && sequence(a.Number) != sequence(b.Number) {
			return sequence(a.Number) < sequence(b.Number)
		}
		if a.rank != b.rank {
			return a.rank < b.rank
		}
	}
	if a.title != b.title {
		return a.title < b.title
	}
	return a.ID < b.ID
}

func (c *Client) isAuthor(id string) bool {
	if c.AccessChanged() || !keyPattern.MatchString(id) {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.ContainsFunc(c.shelf.Items, func(b edition) bool {
		return slices.ContainsFunc(b.Contributors, func(p person) bool { return p.ID == id })
	})
}
func (c *Client) Portrait(id string) ([]byte, error) {
	if !c.isAuthor(id) {
		return nil, missing
	}
	r, err := c.request("/v1/portraits/"+id, "", "", "", 5<<20)
	if err != nil {
		return nil, err
	}
	return r.Data, nil
}
func (c *Client) Biography(id string) (string, error) {
	if !c.isAuthor(id) {
		return "", nil
	}
	var profile struct{ ID, Description string }
	if err := c.get("/v1/authors/"+id, 256<<10, &profile); err != nil {
		if err == missing {
			return "", nil
		}
		return "", err
	}
	if profile.ID != id {
		return "", invalid
	}
	return DescriptionText(profile.Description), nil
}

type activity struct {
	ID, Item, Ebook, Kind, State, Cause string
	Progress                            int
	Updated                             int64
	Revision                            *int64
	Expired                             bool
	Refresh                             bool
}

// A visible activity change invalidates the controls computed from the last
// item response. Fetch that item, never infer permission from the activity.
func (j activity) refreshJob(b *edition) bool {
	if j.Kind != "align" || j.Expired || j.Revision == nil || *j.Revision < 0 ||
		b.Kind != "audio" || j.Ebook == "" || j.Ebook != b.Pair {
		return false
	}
	if old := b.Analysis; old != nil && old.ID == j.ID {
		return *j.Revision > old.Revision || *j.Revision == old.Revision && j.State != old.State
	}
	// Completed jobs from earlier matches remain in Activity.
	return (&job{State: j.State}).accepts("cancel")
}

func (c *Client) Activity() (string, error) {
	if c.AccessChanged() {
		return "", denied
	}
	var res struct{ Jobs []activity }
	err := c.get("/v1/activity", 1<<20, &res)
	if err != nil && err != missing {
		return "", err
	}
	jobs := []activity{}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.AccessChanged() {
		return "", denied
	}
	if err == missing {
		for _, b := range c.shelf.Items {
			if j := b.Analysis; b.Kind == "audio" && j != nil {
				jobs = append(jobs, activity{ID: j.ID, Item: b.ID, Ebook: b.Pair, Kind: "align", State: j.State,
					Progress: j.Progress, Cause: j.Cause, Revision: &j.Revision})
			}
		}
	} else {
		for _, j := range res.Jobs {
			if b := c.shelf.find(j.Item); b != nil && keyPattern.MatchString(j.ID) && (j.Ebook == "" || b.Pair == j.Ebook) {
				j.Refresh = j.refreshJob(b)
				jobs = append(jobs, j)
			}
		}
	}
	return encode(jobs), nil
}
