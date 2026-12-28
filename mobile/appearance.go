package mobile

import (
	_ "embed"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"sync"
	"time"
	_ "time/tzdata"
)

type sample struct {
	Background, Text, Accent string
	Generated                bool
}
type theme struct {
	ID, Name    string
	Light, Dark sample
}
type appearance struct {
	Revision, Mode, Theme, Night, DefaultTheme string
	Themes                                     []theme
	Conflict, Unsupported                      bool
}

var modes = []string{"light", "dark", "contrast", "day", "system"}
var literal = regexp.MustCompile("^#[A-Fa-f0-9]{6}$")

func (s sample) valid() bool {
	return literal.MatchString(s.Background) && literal.MatchString(s.Text) && literal.MatchString(s.Accent)
}
func (a *appearance) normalize() error {
	if a.Revision == "" || len(a.Themes) == 0 {
		return invalid
	}
	if !slices.Contains(modes, a.Mode) {
		a.Mode = "system"
	}
	seen := map[string]bool{}
	for _, t := range a.Themes {
		if t.ID == "" || t.ID == "same" || seen[t.ID] || !t.Light.valid() || !t.Dark.valid() {
			return invalid
		}
		seen[t.ID] = true
	}
	if !seen["paper"] {
		return invalid
	}
	if !seen[a.DefaultTheme] {
		a.DefaultTheme = "paper"
	}
	if !seen[a.Theme] {
		a.Theme = ""
	}
	if a.Night != "same" && !seen[a.Night] {
		a.Night = ""
	}
	return nil
}

// Appearance is called by a separate native serial queue. A blank revision
// performs a read. A stale edit only reads back the winning choice.
func (c *Client) Appearance(revision, mode, main, night string) (string, error) {
	const path = "/v1/appearance"
	body := ""
	if revision != "" {
		if !slices.Contains(modes, mode) {
			return "", invalid
		}
		body = encode(map[string]string{"revision": revision, "mode": mode, "theme": main, "night": night})
	}
	r, err := c.request(path, body, "", "", 2<<20)
	stale := err == conflict
	if stale {
		r, err = c.request(path, "", "", "", 2<<20)
	}
	if err == missing || (body == "" && err == denied) {
		return encode(appearance{Unsupported: true, Themes: []theme{}}), nil
	}
	if err != nil {
		return "", err
	}
	var a appearance
	if json.Unmarshal(r.Data, &a) != nil || a.normalize() != nil {
		return "", invalid
	}
	a.Conflict = stale
	a.Unsupported = false
	return encode(a), nil
}

// IANA reference coordinates and daylight formula adapted from Pagehound
// browser/src/appearance.rs. Only the local time zone is consulted.
//
//go:embed zones.json
var zoneData []byte
var coordinates = sync.OnceValue(func() map[string][2]float64 {
	var zones map[string][2]float64
	_ = json.Unmarshal(zoneData, &zones)
	return zones
})

func IsNight(zone string, unixSeconds, offsetMinutes int64) bool {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.FixedZone("", int(offsetMinutes)*60)
	}
	now := time.Unix(unixSeconds, 0).In(loc)
	minute := now.Hour()*60 + now.Minute()
	p, known := coordinates()[zone]
	if !known {
		return minute < 360 || minute >= 1080
	}
	y := now.Year()
	n := math.Floor(now.Sub(time.Date(y, 1, 1, 0, 0, 0, 0, loc)).Hours() / 24)
	a := n * 2 * math.Pi / float64(time.Date(y, 12, 31, 0, 0, 0, 0, loc).YearDay())
	lat := p[0] * math.Pi / 180
	e := 229.18 * (.000075 + .001868*math.Cos(a) - .032077*math.Sin(a) - .014615*math.Cos(2*a) - .040849*math.Sin(2*a))
	d := .006918 - .399912*math.Cos(a) + .070257*math.Sin(a) - .006758*math.Cos(2*a) + .000907*math.Sin(2*a) - .002697*math.Cos(3*a) + .00148*math.Sin(3*a)
	angle := (math.Cos(90.833*math.Pi/180) - math.Sin(lat)*math.Sin(d)) / (math.Cos(lat) * math.Cos(d))
	if math.Abs(angle) >= 1 {
		return angle > 0
	}
	_, offset := now.Zone()
	noon := 720 - 4*p[1] - e + float64(offset)/60
	span := math.Acos(angle) * 720 / math.Pi
	wrap := func(t float64) int { return (int(math.Round(t)) + 2880) % 1440 }
	return outsideDay(minute, wrap(noon-span), wrap(noon+span))
}
func outsideDay(minute, rise, set int) bool {
	if rise < set {
		return minute < rise || minute >= set
	}
	return minute < rise && minute >= set
}
