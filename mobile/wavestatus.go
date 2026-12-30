package mobile

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// More than this many failures come from something bigger than one book,
// like a drive that went offline. They share one entry in Activity.
const waveListed = 3

// The server's background pass as this account sees it (docs/NATIVE.md,
// "Waveform progress"). Older servers omit it, and then nothing is shown.
type waveStatus struct {
	Ready, Total, Waiting int
	Current               string
	SecondsLeft           *int64
	Resting               bool
	Failed                []waveFailure
	Retrying, Unavailable []string
}
type waveFailure struct {
	Item    string
	RetryAt int64
}

// The shelf's paths were complete at this count.
type waveCheckup struct {
	ready int
	idle  bool
}

func (w *waveStatus) normalize() {
	unique := func(ids []string) []string {
		var kept []string
		for _, id := range ids {
			if !slices.Contains(kept, id) {
				kept = append(kept, id)
			}
		}
		return kept
	}
	w.Retrying, w.Unavailable = unique(w.Retrying), unique(w.Unavailable)
	var failed []waveFailure
	for _, f := range w.Failed {
		if w.failure(f.Item, failed) == nil {
			failed = append(failed, f)
		}
	}
	w.Failed = failed
}
func (w *waveStatus) failure(id string, in []waveFailure) *waveFailure {
	if i := slices.IndexFunc(in, func(f waveFailure) bool { return f.Item == id }); i >= 0 {
		return &in[i]
	}
	return nil
}
func (w *waveStatus) counted() bool {
	return w.Ready >= 0 && w.Waiting >= 0 && w.Ready+w.Waiting+len(w.Failed) == w.Total
}

// Outside the administrator's hours nothing changes, so don't keep asking.
func (w *waveStatus) moving() bool { return w.Waiting > 0 && (!w.Resting || w.Current != "") }
func (w *waveStatus) checkup() waveCheckup {
	return waveCheckup{w.Ready, w.Waiting == 0}
}

type waveSummary struct {
	Ready, Detail string
	Meter         float64 // -1 for none
}
type waveRow struct {
	Heading, Label, Text string
	Retry, First         bool
}
type waveFailures struct {
	Title, Text string
	Items       []string
	Retry       bool
}
type activityEntry struct {
	Key, Item string
	Jobs      []activity
	Wave      *waveRow
	Failures  *waveFailures
}
type activityView struct {
	Summary *waveSummary
	Entries []activityEntry
	Empty   string
	Every   int   // seconds until the next refresh, or 0
	Paths   int64 // WavePaths when this was built
}

func hoursText(seconds float64) string {
	minutes := int(math.Round(seconds / 60))
	if minutes >= 60 {
		return fmt.Sprintf("%d hr %d min", minutes/60, minutes%60)
	}
	return fmt.Sprintf("%d min", minutes)
}

func (w *waveStatus) summary() *waveSummary {
	if !w.counted() || w.Total == 0 {
		return nil
	}
	s := &waveSummary{Ready: fmt.Sprintf("%d of %d ready", w.Ready, w.Total), Meter: -1}
	if w.Ready == w.Total {
		s.Ready = fmt.Sprintf("All %d ready", w.Total)
		return s
	}
	var parts []string
	if w.Waiting > 0 {
		s.Meter = float64(w.Ready) / float64(w.Total)
		left := fmt.Sprintf("%d left to draw", w.Waiting)
		if w.Resting {
			left += " during the analysis hours set in Administration"
		} else if t := w.SecondsLeft; t != nil && *t >= 60 {
			left += ", about " + hoursText(float64(*t))
		} else if t != nil && *t >= 0 {
			left += ", less than a minute"
		}
		parts = append(parts, left)
	}
	if n := len(w.Failed); n == 1 {
		parts = append(parts, "1 needs attention")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d need attention", n))
	}
	s.Detail = strings.Join(parts, " · ")
	return s
}

func retryText(at int64, now time.Time) string {
	const hour = int64(time.Hour / time.Millisecond)
	left := at - now.UnixMilli()
	if left < hour {
		return "within the hour"
	}
	if hours := (left + hour/2) / hour; hours > 1 {
		return fmt.Sprintf("in about %d hours", hours)
	}
	return "in about an hour"
}

// One recording's state, in the contract's order. known is false while the
// shelf may be missing a finished waveform. Then say nothing, never guess.
func (w *waveStatus) row(b *edition, known bool, now time.Time) *waveRow {
	if b == nil || b.Kind != "audio" {
		return nil
	}
	if b.wavePath() != "" {
		return &waveRow{Label: "Waveform ready"}
	}
	r := &waveRow{Heading: "Waveform"}
	if slices.Contains(w.Unavailable, b.ID) {
		r.Label, r.Text = "Not available", "This recording is too long for a waveform."
	} else if w.Current == b.ID {
		r.Label = "Drawing now"
	} else if f := w.failure(b.ID, w.Failed); f != nil {
		r.Label = "Needs attention"
		r.Text = "Couldn’t read the audio. Check that its file is available. Pagehound will queue another try " + retryText(f.RetryAt, now) + "."
	} else if w.Waiting > 0 && known || slices.Contains(w.Retrying, b.ID) {
		r.Label = "Waiting to start"
		if w.Resting {
			r.Text = "It will start during the analysis hours set in Administration."
		}
	} else {
		return nil
	}
	return r
}

// Paths can finish while the app is in the background, so the shelf can be
// behind this reply. Call with c.mu held for reading.
func (c *Client) wavesKnown(w *waveStatus) bool {
	if c.waveCheck != nil && *c.waveCheck == w.checkup() {
		return true
	}
	drawn := 0
	for i := range c.shelf.Items {
		b := &c.shelf.Items[i]
		if b.wavePath() != "" {
			drawn++
		} else if b.Kind == "audio" && w.Waiting == 0 && w.failure(b.ID, w.Failed) == nil && !slices.Contains(w.Unavailable, b.ID) {
			return false
		}
	}
	return drawn >= w.Ready
}

// One catalog delta brings in every finished waveform, with the same access
// checks as the regular poll. Pass the books in use so a changed pair or
// library still closes them first.
func (c *Client) catchUp(w *waveStatus, reading, playing string) bool {
	for range 2 {
		c.mu.RLock()
		known := c.wavesKnown(w)
		c.mu.RUnlock()
		if known {
			return true
		}
		switch c.checkCatalog(reading, playing) {
		case checkApplied:
			c.mu.Lock()
			defer c.mu.Unlock()
			checked := w.checkup()
			c.waveCheck = &checked
			return true
		case checkSkipped:
			return false
		}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.wavesKnown(w)
}

// WavePaths changes when a waveform arrives by a catalog check. A view of
// waveform status can then ask once more without polling.
func (c *Client) WavePaths() int64 { return c.wavePaths.Load() }

func (c *Client) fetchActivity() ([]activity, *waveStatus, error) {
	if c.AccessChanged() {
		return nil, nil, denied
	}
	var res struct {
		Jobs      []activity
		Waveforms *waveStatus
	}
	err := c.get("/v1/activity", 1<<20, &res)
	if err != nil && err != missing {
		return nil, nil, err
	}
	jobs := []activity{}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.AccessChanged() {
		return nil, nil, denied
	}
	if err == missing {
		for _, b := range c.shelf.Items {
			if j := b.Analysis; b.Kind == "audio" && j != nil {
				jobs = append(jobs, activity{ID: j.ID, Item: b.ID, Ebook: b.Pair, Kind: "align", State: j.State,
					Progress: j.Progress, Cause: j.Cause, Revision: &j.Revision})
			}
		}
		return jobs, nil, nil
	}
	seen := map[string]bool{}
	for _, j := range res.Jobs {
		if b := c.shelf.find(j.Item); b != nil && !seen[j.ID] && keyPattern.MatchString(j.ID) && (j.Ebook == "" || b.Pair == j.Ebook) {
			seen[j.ID] = true
			j.Refresh = j.refreshJob(b)
			jobs = append(jobs, j)
		}
	}
	if res.Waveforms != nil {
		res.Waveforms.normalize()
	}
	return jobs, res.Waveforms, nil
}

// Activity lists each book once, with all its work under one title. An
// empty answer was overtaken by a retry. Ask again and keep what is shown.
func (c *Client) Activity(reading, playing string) (string, error) {
	retries, clear := c.retryRound()
	if !clear {
		return "", nil
	}
	paths := c.WavePaths()
	jobs, w, err := c.fetchActivity()
	if err != nil {
		return "", err
	}
	v := activityView{Entries: []activityEntry{}, Paths: paths}
	if w == nil {
		for _, j := range jobs {
			key := j.ID
			if key == "" {
				key = "align:" + j.Item
			}
			v.Entries = append(v.Entries, activityEntry{Key: key, Item: j.Item, Jobs: []activity{j}})
		}
		v.Every = 12
		if len(v.Entries) == 0 {
			v.Empty = "No jobs yet."
		}
		return encode(v), nil
	}
	known := c.catchUp(w, reading, playing)
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.Closed() {
		return "", expired
	}
	if c.AccessChanged() {
		return "", denied
	}
	if now, _ := c.retryRound(); now != retries {
		return "", nil
	}
	v.Paths = c.WavePaths()
	v.Summary = w.summary()
	v.Entries = c.activityEntries(jobs, w, known, time.Now())
	if len(v.Entries) == 0 && w.Waiting <= 0 {
		v.Empty = "No jobs yet."
		if v.Summary != nil {
			v.Empty = "Nothing else is running."
		}
	}
	// A job's own progress keeps refreshing outside the analysis hours.
	if w.moving() || slices.ContainsFunc(jobs, func(j activity) bool {
		return slices.Contains([]string{"requested", "queued", "running", "paused", "stopping"}, j.State)
	}) {
		v.Every = 10
	}
	return encode(v), nil
}

// Call with c.mu held for reading.
func (c *Client) activityEntries(jobs []activity, w *waveStatus, known bool, now time.Time) []activityEntry {
	books := []activityEntry{}
	index := func(id string) int {
		return slices.IndexFunc(books, func(e activityEntry) bool { return e.Item == id })
	}
	for _, j := range jobs {
		if i := index(j.Item); i >= 0 {
			books[i].Jobs = append(books[i].Jobs, j)
		} else {
			books = append(books, activityEntry{Key: j.Item, Item: j.Item, Jobs: []activity{j}})
		}
	}
	// Books that lead the list because of their waveform.
	many := len(w.Failed) > waveListed
	var news []string
	if w.Current != "" {
		news = append(news, w.Current)
	}
	if !many {
		for _, f := range w.Failed {
			news = append(news, f.Item)
		}
	}
	if len(w.Retrying) <= waveListed {
		news = append(news, w.Retrying...)
	}
	news = slices.DeleteFunc(news, func(id string) bool {
		b := c.shelf.find(id)
		return b == nil || b.Kind != "audio" || b.wavePath() != ""
	})
	for _, id := range news {
		if index(id) < 0 {
			books = append(books, activityEntry{Key: id, Item: id, Jobs: []activity{}})
		}
	}
	rank := func(id string) int {
		if i := slices.Index(news, id); i >= 0 {
			return i
		}
		return len(news)
	}
	slices.SortStableFunc(books, func(a, b activityEntry) int { return rank(a.Item) - rank(b.Item) })
	for i := range books {
		e := &books[i]
		if e.Wave = w.row(c.shelf.find(e.Item), known, now); e.Wave != nil {
			e.Wave.First = slices.Contains(news, e.Item)
			e.Wave.Retry = c.shelf.Analyze && !many && w.failure(e.Item, w.Failed) != nil && e.Wave.Label == "Needs attention"
		}
	}
	if !many {
		return books
	}
	shared := &waveFailures{Title: fmt.Sprintf("%d books couldn’t be read", len(w.Failed)), Items: []string{}, Retry: c.shelf.Analyze,
		Text: "Pagehound needs their audio to draw a waveform. Check that the files are available. It will queue another try after a day."}
	for _, f := range w.Failed {
		if b := c.shelf.find(f.Item); b != nil && b.Kind == "audio" && b.wavePath() == "" && index(f.Item) < 0 {
			shared.Items = append(shared.Items, f.Item)
		}
	}
	if len(shared.Items) == 0 && !shared.Retry {
		return books
	}
	at := 0
	if len(books) > 0 && books[0].Item == w.Current && len(news) > 0 && news[0] == w.Current {
		at = 1
	}
	return slices.Insert(books, at, activityEntry{Key: "failures", Jobs: []activity{}, Failures: shared})
}

type waveNote struct {
	Ready      bool
	Text       string
	Link, Poll bool
	Paths      int64 // WavePaths when this was built
}

// The number changes when a retry starts and again when it ends. A list
// that overlaps one may still show the failure.
func (c *Client) retryRound() (round int64, clear bool) {
	round = c.waveRetries.Load()
	return round, round%2 == 0
}

var overtaken = errors.New("Pagehound is updating this waveform.")

// WaveformNote says why the player has an even line. An error means nothing
// new is known, so keep what is shown and ask again.
func (c *Client) WaveformNote(id, generation, reading, playing string) (string, error) {
	row := func() *edition {
		if b, ok := c.item(id); ok && b.Kind == "audio" && b.Generation == generation {
			return &b
		}
		return nil
	}
	// Every answer carries the count. Without it the apps would see an
	// arrival each time and ask again at once.
	paths := c.WavePaths()
	b := row()
	if b == nil || c.Offline() {
		return encode(waveNote{Paths: paths}), nil
	}
	if b.wavePath() != "" {
		return encode(waveNote{Ready: true, Paths: paths}), nil
	}
	retries, clear := c.retryRound()
	if !clear {
		return "", overtaken
	}
	_, w, err := c.fetchActivity()
	if err != nil {
		return "", err
	}
	if w == nil {
		return encode(waveNote{Paths: paths}), nil
	}
	n := waveNote{}
	switch {
	case slices.Contains(w.Unavailable, id):
		n.Text = "This recording is too long for a waveform."
	case w.Current == id:
		n = waveNote{Text: "Drawing this book’s waveform now.", Link: true, Poll: true}
	case w.failure(id, w.Failed) != nil:
		n = waveNote{Text: "Couldn’t draw this book’s waveform.", Link: true}
	default:
		known := c.catchUp(w, reading, playing)
		paths = c.WavePaths()
		if c.Closed() {
			return "", expired
		}
		if c.AccessChanged() {
			return "", denied
		}
		if b = row(); b == nil {
			return encode(waveNote{Paths: paths}), nil
		}
		if b.wavePath() != "" {
			return encode(waveNote{Ready: true, Paths: paths}), nil
		}
		n.Poll = w.moving()
		if w.Waiting > 0 && known || slices.Contains(w.Retrying, id) {
			n.Text, n.Link = "Waveform waiting its turn.", true
			if w.Resting {
				n.Text = "Waveform waiting for your server’s analysis hours."
			}
		}
	}
	if now, _ := c.retryRound(); now != retries {
		return "", overtaken
	}
	n.Paths = paths
	return encode(n), nil
}

// RetryWaveforms puts one failed recording next in line, or all of them
// with an empty item. It holds no lock that a place save needs.
func (c *Client) RetryWaveforms(item string) error {
	if c.Offline() {
		return onlineOnly
	}
	if c.Closed() {
		return expired
	}
	c.mu.RLock()
	b, allowed := c.shelf.find(item), c.shelf.Analyze
	c.mu.RUnlock()
	if !allowed {
		return denied
	}
	values := fields{}
	if item != "" {
		if b == nil || b.Kind != "audio" {
			return missing
		}
		values["item"] = item
	}
	c.retrying.Lock()
	defer c.retrying.Unlock()
	c.waveRetries.Add(1)
	defer c.waveRetries.Add(1)
	_, err := c.request("/v1/manage", encode(fields{"area": "activity", "action": "retry-waveforms", "values": values}), "", "", 8<<20)
	if err == offline || err == invalid {
		return errors.New("Couldn’t confirm that. Refresh to check before trying again.")
	}
	return err
}
