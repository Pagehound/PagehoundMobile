package mobile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"slices"
	"strconv"
	"strings"
)

type option struct{ Value, Label string }
type input struct {
	Key, Label, Kind, Value string
	Required                bool
	Choices                 []option
}
type operation struct {
	ID, Label, Detail, Confirmation, Image string
	Destructive                            bool
	Values                                 map[string]string
	Fields                                 []input
	Colors                                 []string
}
type group struct {
	Title, Detail, Output, Format string
	Actions                       []operation
}
type panel struct {
	Title, Revision, Message string
	Changed                  bool
	Sections                 []group
}
type management struct {
	target, revision string
	actions          map[string]operation
	outputs          map[string]string
}

var upgrade = errors.New("Update Pagehound to use these controls.")
var allowedActions = map[string]string{
	"settings": "preferences revoke", "admin": "general library private-libraries analysis conversion permissions scan default-theme remove-theme create-user edit-user disable-user enable-user reset-password revoke-user",
	"add-reader": "invite", "themes": "search preview install remove", "edit": "search match save restore",
	"covers": "search save restore", "portraits": "search save restore", "convert": "start discard", "epub": "search read preview add discard", "activity": "pause resume cancel discard",
}

func resource(target string) (string, string) {
	t := strings.TrimPrefix(target, "/")
	if strings.HasPrefix(t, "activity?job=") {
		return "activity", ""
	}
	area, id, _ := strings.Cut(t, "/")
	return area, id
}
func (a operation) valid(area string) bool {
	if !slices.Contains(strings.Fields(allowedActions[area]), a.ID) || a.Label == "" || len(a.Values) > 128 || len(a.Fields) > 128 || len(a.Colors) > 32 {
		return false
	}
	if a.Image != "" && (!keyPattern.MatchString(a.Image) || area != "covers" && area != "portraits") {
		return false
	}
	for _, v := range a.Colors {
		if !colorCode.MatchString(v) {
			return false
		}
	}
	seen := map[string]bool{}
	for k := range a.Values {
		if !keyPattern.MatchString(k) {
			return false
		}
		seen[k] = true
	}
	for _, f := range a.Fields {
		if !keyPattern.MatchString(f.Key) || seen[f.Key] || len(f.Choices) > 4096 {
			return false
		}
		seen[f.Key] = true
		switch f.Kind {
		case "text", "multiline", "number", "toggle":
		case "password":
			if f.Value != "" {
				return false
			}
		case "choice", "multi":
		default:
			return false
		}
	}
	return true
}
func (a operation) values(raw string) (map[string]string, error) {
	var provided map[string]string
	if len(raw) > 512<<10 || json.Unmarshal([]byte(raw), &provided) != nil {
		return nil, invalid
	}
	values := map[string]string{}
	for _, f := range a.Fields {
		v, has := provided[f.Key]
		if !has {
			v = f.Value
		}
		delete(provided, f.Key)
		if f.Required && strings.TrimSpace(v) == "" {
			return nil, errors.New("Complete " + f.Label + ".")
		}
		if f.Kind == "toggle" && v != "0" && v != "1" {
			return nil, invalid
		}
		if (f.Kind == "multi" || f.Kind == "choice") && v != "" {
			selected := []string{v}
			if f.Kind == "multi" {
				selected = strings.Split(v, ",")
			}
			for _, key := range selected {
				if !slices.ContainsFunc(f.Choices, func(o option) bool { return o.Value == key }) {
					return nil, invalid
				}
			}
		}
		values[f.Key] = v
	}
	if len(provided) != 0 {
		return nil, invalid
	}
	for k, v := range a.Values {
		values[k] = v
	}
	return values, nil
}

// Issue a one-use handle for each action. Fixed server values and the revision
// stay out of native state and cannot be substituted by editable fields.
func (c *Client) presentPanel(target string, data []byte) (string, error) {
	area, _ := resource(target)
	var p panel
	if json.Unmarshal(data, &p) != nil || p.Sections == nil || len(p.Sections) > 4096 {
		return "", invalid
	}
	c.mu.RLock()
	canExport := c.shelf.Download && c.shelf.Convert
	c.mu.RUnlock()
	state := management{target, p.Revision, map[string]operation{}, map[string]string{}}
	for i := range p.Sections {
		s := &p.Sections[i]
		if s.Actions == nil || len(s.Actions) > 4096 {
			return "", invalid
		}
		if s.Output != "" {
			if area != "activity" && area != "convert" || !keyPattern.MatchString(s.Output) || !slices.Contains([]string{"mp3", "m4b", "opus"}, s.Format) {
				return "", upgrade
			}
			if canExport {
				state.outputs[s.Output] = s.Format
			} else {
				s.Output = ""
			}
		}
		for j := range s.Actions {
			a := &s.Actions[j]
			for k := range a.Fields {
				f := &a.Fields[k]
				if f.Kind == "choice" && f.Value != "" && !slices.ContainsFunc(f.Choices, func(o option) bool { return o.Value == f.Value }) {
					f.Value = ""
					f.Required = true
				}
			}
			if !a.valid(area) {
				return "", upgrade
			}
			id := uuid()
			state.actions[id] = *a
			a.ID = id
			a.Values = nil
		}
	}
	c.tools = state
	if area == "portraits" || area == "covers" {
		c.artTarget, c.artToken = target, p.Revision
	}
	p.Revision = ""
	return encode(p), nil
}

func (c *Client) OpenTools(target string) (string, error) {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.stale.Load() || !c.allowedTarget(target) || target == "/upload" {
		return "", denied
	}
	c.artTarget, c.artToken = "", ""
	c.tools = management{target: target}
	c.stale.Store(true)
	return encode(fields{"target": target}), nil
}
func (c *Client) CloseTools() error {
	c.writes.Lock()
	defer c.writes.Unlock()
	c.tools = management{}
	return nil
}
func (c *Client) Management(target, handle, raw string) (string, error) {
	c.writes.Lock()
	defer c.writes.Unlock()
	if !c.stale.Load() || !c.allowedTarget(target) || target != c.tools.target || c.Closed() {
		return "", denied
	}
	area, id := resource(target)
	body := fields{"area": area}
	if id != "" {
		body["id"] = id
	}
	if handle != "" {
		a, ok := c.tools.actions[handle]
		if !ok {
			return "", conflict
		}
		values, err := a.values(raw)
		if err != nil {
			return "", err
		}
		body["action"], body["revision"], body["values"] = a.ID, c.tools.revision, values
	}
	encoded := encode(body)
	if len(encoded) > 512<<10 {
		return "", errors.New("This change is too large. Shorten the text and try again.")
	}
	c.tools = management{target: target}
	r, err := c.request("/v1/manage", encoded, "", "", 8<<20)
	if err != nil {
		if handle != "" && (err == offline || err == invalid) {
			return "", errors.New("Couldn’t confirm that change. Reload to check before trying again.")
		}
		return "", err
	}
	return c.presentPanel(target, r.Data)
}
func (c *Client) Artwork(handle string) ([]byte, error) {
	c.writes.Lock()
	a, ok := c.tools.actions[handle]
	c.writes.Unlock()
	if !ok || a.Image == "" {
		return nil, denied
	}
	return c.artwork(a.Image)
}
func (c *Client) artwork(nonce string) ([]byte, error) {
	if !keyPattern.MatchString(nonce) {
		return nil, invalid
	}
	r, err := c.request("/v1/art/image/"+nonce, "", "", "", 8<<20)
	if err != nil {
		return nil, err
	}
	info, err := jpeg.DecodeConfig(bytes.NewReader(r.Data))
	if err != nil || info.Width > 4096 || info.Height > 4096 || info.Width*info.Height > 4000000 {
		return nil, invalid
	}
	return r.Data, nil
}

// Output exposes one explicitly selected, completed conversion to the
// native document picker. It cannot address arbitrary server paths.
type Output struct {
	client        *Client
	job           string
	offset, total int64
}

func (c *Client) Conversion(job string) *Output {
	c.writes.Lock()
	defer c.writes.Unlock()
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !keyPattern.MatchString(job) || c.tools.outputs[job] == "" || !c.shelf.Convert || !c.shelf.Download || !c.stale.Load() {
		return nil
	}
	return &Output{client: c, job: job}
}
func (o *Output) More() bool { return o.total == 0 || o.offset < o.total }
func (o *Output) Next() ([]byte, error) {
	c := o.client
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.Closed() || !o.More() || !c.stale.Load() || c.tools.outputs[o.job] == "" {
		return nil, denied
	}
	tag := "\"" + o.job + "\""
	span := fmt.Sprintf("bytes=%d-%d", o.offset, o.offset+blockSize-1)
	r, err := c.request("/v1/output/"+o.job, "", span, tag, blockSize)
	if err != nil {
		return nil, err
	}
	_, raw, ok := strings.Cut(r.Span, "/")
	size, err := strconv.ParseInt(raw, 10, 64)
	end := min(o.offset+blockSize, size)
	if !ok || err != nil || r.Tag != tag || size <= o.offset || size > 1<<42 || o.total != 0 && o.total != size || int64(len(r.Data)) != end-o.offset || r.Span != fmt.Sprintf("bytes %d-%d/%d", o.offset, end-1, size) {
		return nil, invalid
	}
	o.offset = end
	o.total = size
	return r.Data, nil
}
