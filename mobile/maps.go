package mobile

import (
	"errors"
	"math"
	"slices"
	"sort"
)

type cueMap struct {
	ID, Ebook, Audio, EbookGeneration, AudioGeneration string
	Version                                            int
	Tracks                                             []track
	Spine                                              []section
	Anchors                                            [][4]int64
	Gaps                                               [][2]int64
	validated                                          map[int]bool
}

func (m *cueMap) valid(e, a edition) bool {
	if m.Version != 1 || m.ID != e.MapID || m.ID != a.MapID || e.Pair != a.ID || a.Pair != e.ID || e.ID != m.Ebook || a.ID != m.Audio || e.Generation != m.EbookGeneration || a.Generation != m.AudioGeneration || len(m.Tracks) != len(a.Tracks) || len(m.Spine) == 0 || len(m.Spine) > 4096 || len(m.Anchors) == 0 || len(m.Anchors) > 800000 {
		return false
	}
	for i, t := range m.Tracks {
		want := a.Tracks[i]
		if t.Bytes != want.Bytes || t.SHA256 != want.SHA256 || math.Abs(t.Seconds-want.Seconds) > .001 || math.Abs(t.Offset-want.Offset) > .001 {
			return false
		}
	}
	if p := e.TextProfile; p != nil && (p.Version != 1 || !slices.Equal(p.Spine, m.Spine)) {
		return false
	}
	bounds := []int64{0}
	for _, part := range m.Spine {
		if part.Words < 0 || part.Words > 800000 || !hexDigest.MatchString(part.SHA256) {
			return false
		}
		bounds = append(bounds, bounds[len(bounds)-1]+int64(part.Words))
	}
	duration := int64(a.duration() * 1000)
	last, word := int64(-1), int64(-1)
	for _, p := range m.Anchors {
		i := p[2]
		if p[0] <= last || p[0] >= duration || p[1] <= word || i < 0 || i >= int64(len(m.Spine)) || p[1] < bounds[i] || p[1] >= bounds[i+1] || p[3] < 0 || p[3] > 100000 {
			return false
		}
		last = p[0]
		word = p[1]
	}
	last = 0
	for _, gap := range m.Gaps {
		if gap[0] < last || gap[1] <= gap[0] || gap[1] > duration {
			return false
		}
		last = gap[1]
	}
	return true
}
func (c *Client) hasMap(id string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.active != nil && c.active.ID == id
}
func (c *Client) prepare(e, a edition) error {
	if !keyPattern.MatchString(e.MapID) {
		return invalid
	}
	if c.hasMap(e.MapID) {
		return nil
	}
	var m cueMap
	if err := c.get("/v1/maps/"+e.MapID, 32<<20, &m); err != nil {
		return err
	}
	if !m.valid(e, a) {
		return invalid
	}
	m.validated = map[int]bool{}
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.shelf.find(e.ID)
	if c.Closed() || b == nil || b.MapID != e.MapID || b.Generation != e.Generation || !c.shelf.Download {
		return conflict
	}
	if c.active == nil || c.active.ID != m.ID {
		c.active = &m
	}
	return nil
}
func (c *Client) verify(e edition, i, total int, rows []string) bool {
	fp := fingerprint(rows)
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.active
	if m == nil || m.ID != e.MapID || len(m.Spine) != total || m.Spine[i] != fp {
		return false
	}
	for _, p := range m.Anchors {
		if int(p[2]) == i && p[3] >= int64(len(rows)) {
			return false
		}
	}
	m.validated[i] = true
	return true
}
func (c *Client) word(e edition, spine, para int) (int64, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	m := c.active
	if m != nil && m.ID == e.MapID && m.validated[spine] {
		for _, p := range m.Anchors {
			if int(p[2]) == spine && int(p[3]) == para {
				return p[1], true
			}
		}
	}
	return 0, false
}

// Cue packs a zero-based spine and paragraph into one integer for the native
// clock callbacks. A negative value means no narration at this time.
// Only a section returned as Ready may paint the paragraph.
func (c *Client) Cue(audio string, seconds float64) int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	m := c.active
	if m == nil || m.Audio != audio {
		return -1
	}
	ms := int64(math.Round(seconds * 1000))
	g := sort.Search(len(m.Gaps), func(i int) bool { return m.Gaps[i][1] > ms })
	if g < len(m.Gaps) && m.Gaps[g][0] <= ms {
		return -1
	}
	i := sort.Search(len(m.Anchors), func(i int) bool { return m.Anchors[i][0] > ms }) - 1
	if i < 0 {
		return -1
	}
	p := m.Anchors[i]
	if p[0] != ms && (i+1 >= len(m.Anchors) || m.Anchors[i+1][0]-p[0] > 5000 || m.Anchors[i+1][1]-p[1] > 12) {
		return -1
	}
	return p[2]*100001 + p[3]
}

func (b edition) unheld(m edition) bool {
	return !b.MigrationHeld && !m.MigrationHeld && !b.ListeningHeld && !m.ListeningHeld && len(b.Held) == 0 && len(m.Held) == 0
}

func (c *Client) CanFollow(id string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e := c.shelf.find(id)
	if e == nil || e.Kind != "epub" || !c.shelf.Download || e.Follow == "apart" || e.MapID == "" {
		return false
	}
	a := c.shelf.find(e.Pair)
	return a != nil && a.Pair == id && a.MapID == e.MapID && a.Follow != "apart" && e.unheld(*a)
}

// StartAlong is explicit consent to move the other edition. Read the selected
// place after draining the player. Verify the exact passage before writing.
func (c *Client) StartAlong(id string, fromText bool) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.stale.Load() || !c.CanFollow(id) {
		return conflict
	}
	e, _ := c.item(id)
	a, _ := c.item(e.Pair)
	noMatch := errors.New("There’s no matching passage here. Try another position.")
	if e.Place.Finished || a.Place.Finished || a.duration() <= 15 {
		return errors.New("Both editions must be unfinished and have matching narration.")
	}
	if err := c.prepare(e, a); err != nil {
		return err
	}
	index, para := 0, e.Place.Paragraph
	if fromText {
		if e.Place.Spine == nil {
			return noMatch
		}
		index = *e.Place.Spine
	} else {
		cue := c.Cue(a.ID, a.Place.Seconds)
		if cue < 0 {
			return noMatch
		}
		index, para = int(cue/100001), int(cue%100001)
	}
	if _, err := c.Section(id, index); err != nil {
		return err
	}
	word, ok := c.word(e, index, para)
	if !ok {
		return noMatch
	}
	var err error
	if fromText {
		c.mu.RLock()
		mapped := false
		if m := c.active; m != nil && m.ID == e.MapID {
			i := sort.Search(len(m.Anchors), func(i int) bool { return m.Anchors[i][1] >= word })
			mapped = i < len(m.Anchors) && m.Anchors[i][1] == word && a.duration()-float64(m.Anchors[i][0])/1000 >= 15
		}
		c.mu.RUnlock()
		if !mapped {
			return noMatch
		}
		err = c.change(e.ID, "place", "consent", 0, index, para)
	} else {
		err = c.change(a.ID, "place", "consent", a.Place.Seconds, 0, 0)
	}
	if err != nil {
		return err
	}
	if updated, ok := c.item(id); !ok || !updated.Tied {
		return noMatch
	}
	return nil
}
