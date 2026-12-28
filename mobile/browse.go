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
	c.mu.RLock()
	defer c.mu.RUnlock()
	return encode(c.shelf.browse(kind, group, search, format, state, order, branch))
}
func (s *library) browse(kind, group, search, format, state, order, branch string) []tile {
	needle := fold(search)
	groups := map[string]*tile{}
	members := map[string][]*collection{}
	ranks := map[string]int{}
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
			if group == v.ID && v.Shared {
				ranks[id] = index + 1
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
		if b.Kind == "audio" && b.Pair != "" {
			continue
		}
		pair := s.find(b.Pair)
		if pair == nil && format != "" && format != b.Kind {
			continue
		}
		if branch != "" && b.Library != branch && (pair == nil || pair.Library != branch) {
			continue
		}
		row := tile{ID: b.ID, Name: b.Title, title: fold(b.Title), author: fold(b.Author), Status: "Not started"}
		matched := map[string]bool{}
		match := needle == ""
		current, finished := false, false
		add := func(id, name, number string) {
			if name == "" || matched[id] {
				return
			}
			matched[id] = true
			if groups[id] == nil {
				groups[id] = &tile{ID: id, Name: name}
			}
			if group == id {
				row.Number = number
			}
		}
		for _, ed := range []*edition{b, pair} {
			if ed == nil {
				continue
			}
			p := ed.Place
			active := !p.Finished && (p.Seconds > 0 || p.Paragraph > 0 || p.Spine != nil && *p.Spine > 0)
			if active && (!current || p.Updated > row.recent) {
				row.RecentID = ed.ID
				row.recent = p.Updated
			}
			current = current || active
			finished = finished || p.Finished
			if !current {
				row.recent = max(row.recent, p.Updated)
			}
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
					if n := ranks[ed.ID]; n > 0 && (row.rank == 0 || n < row.rank) {
						row.rank = n
					}
				}
			}
		}
		if current {
			row.Status = "In progress"
		} else if finished {
			row.Status = "Finished"
		}
		if !match || state == "current" && !current || state == "finished" && !finished || state == "new" && (current || finished) {
			continue
		}
		if group != "" && !matched[group] {
			continue
		}
		if directory && group == "" {
			for k := range matched {
				g := groups[k]
				g.Count++
				if len(g.Covers) < 3 {
					g.Covers = append(g.Covers, b.ID)
				}
			}
		} else {
			out = append(out, row)
		}
	}
	if directory && group == "" {
		for _, g := range groups {
			if g.Count > 0 || kind == "Collections" && format == "" && state == "" && branch == "" && strings.Contains(fold(g.Name), needle) {
				g.title = fold(g.Name)
				out = append(out, *g)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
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
	})
	return out
}

func (c *Client) isAuthor(id string) bool {
	if !keyPattern.MatchString(id) {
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
	return profile.Description, nil
}

type activity struct {
	ID, Item, Ebook, Kind, State string
	Progress                     int
	Updated                      int64
	Expired                      bool
}

func (c *Client) Activity() (string, error) {
	var res struct{ Jobs []activity }
	err := c.get("/v1/activity", 1<<20, &res)
	if err != nil && err != missing {
		return "", err
	}
	jobs := []activity{}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if err == missing {
		for _, b := range c.shelf.Items {
			if j := b.Analysis; b.Kind == "audio" && j != nil {
				jobs = append(jobs, activity{ID: j.ID, Item: b.ID, Ebook: b.Pair, Kind: "align", State: j.State, Progress: j.Progress})
			}
		}
	} else {
		for _, j := range res.Jobs {
			if b := c.shelf.find(j.Item); b != nil && keyPattern.MatchString(j.ID) && (j.Ebook == "" || b.Pair == j.Ebook) {
				jobs = append(jobs, j)
			}
		}
	}
	return encode(jobs), nil
}
