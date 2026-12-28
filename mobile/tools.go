package mobile

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

type preferences struct {
	Revision, Follow string
	Highlight        bool
}

func (c *Client) Reading() (string, error) {
	var p preferences
	err := c.get("/v1/reading", 8192, &p)
	if err == missing {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if p.Revision == "" || !mode(p.Follow) {
		return "", invalid
	}
	return encode(p), nil
}
func mode(v string) bool { return v == "ask" || v == "apart" || v == "together" }
func (c *Client) SaveReading(revision, follow string, highlight bool) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.stale.Load() || revision == "" || !mode(follow) {
		return conflict
	}
	_, err := c.request("/v1/reading", encode(fields{"revision": revision, "follow": follow, "highlight": highlight}), "", "", 8192)
	if err == conflict {
		c.stale.Store(true)
		if loadErr := c.load(); loadErr != nil {
			return loadErr
		}
		return errors.New("Preferences changed elsewhere. Review the latest choices before saving.")
	}
	if err != nil {
		if err == offline {
			c.stale.Store(true)
		}
		return err
	}
	c.stale.Store(true)
	return c.load()
}

func (c *Client) Server() string { return c.origin }

func (c *Client) allowedTarget(target string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := &c.shelf
	if !s.Tools {
		return false
	}
	switch target {
	case "/settings", "/activity":
		return true
	case "/upload":
		return s.Upload
	case "/admin":
		return s.Admin
	case "/add-reader":
		return s.Invite || s.Admin
	case "/epub":
		return s.Convert
	case "/themes":
		return s.Install
	}
	if job, ok := strings.CutPrefix(target, "/activity?job="); ok {
		return keyPattern.MatchString(job)
	}
	kind, id, ok := strings.Cut(strings.TrimPrefix(target, "/"), "/")
	if !ok || !strings.HasPrefix(target, "/") || !keyPattern.MatchString(id) {
		return false
	}
	if kind == "portraits" {
		if !s.Metadata {
			return false
		}
		for _, b := range s.Items {
			for _, a := range b.Contributors {
				if a.ID == id {
					return true
				}
			}
		}
		return false
	}
	b := s.find(id)
	if b == nil {
		return false
	}
	return kind == "convert" && b.Kind == "audio" && s.Convert || (kind == "covers" || kind == "edit") && s.Metadata
}

// Only native code holds the bearer. A scoped ticket is returned exactly once
// for a fresh private browser, never appended to a URL or the library view.
func (c *Client) OpenTools(target string) (string, error) {
	c.writes.Lock()
	defer c.writes.Unlock()
	if c.stale.Load() || !c.allowedTarget(target) {
		return "", denied
	}
	c.auth.Lock()
	busy := c.toolID != ""
	c.auth.Unlock()
	if busy {
		return "", conflict
	}
	r, err := c.request("/v1/tools", "{}", "", "", 4096)
	if err != nil {
		return "", err
	}
	var grant struct{ ID, Ticket string }
	if json.Unmarshal(r.Data, &grant) != nil || !keyPattern.MatchString(grant.ID) || !keyPattern.MatchString(grant.Ticket) {
		return "", invalid
	}
	c.auth.Lock()
	defer c.auth.Unlock()
	if c.Closed() {
		return "", expired
	}
	c.toolID = grant.ID
	c.stale.Store(true)
	return encode(fields{"url": c.origin + "/web/tools?target=" + url.QueryEscape(target), "ticket": grant.Ticket}), nil
}
func (c *Client) CloseTools() error {
	c.writes.Lock()
	defer c.writes.Unlock()
	c.auth.Lock()
	id := c.toolID
	c.auth.Unlock()
	if id == "" {
		return nil
	}
	if _, err := c.request("/v1/tools/close", encode(fields{"id": id}), "", "", 4096); err != nil && err != missing {
		return err
	}
	c.auth.Lock()
	c.toolID = ""
	c.auth.Unlock()
	return nil
}

// Tool pages must remain at the original HTTPS origin, even on a redirect.
// Restrict top-level navigation to the server forms and their destinations.
func (c *Client) ToolPage(address string) bool {
	if c.Closed() {
		return false
	}
	u, err := url.Parse(address)
	base, _ := url.Parse(c.origin)
	if err != nil || u.User != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, base.Host) || u.RawPath != "" || strings.ContainsAny(address, "\\\r\n") {
		return false
	}
	switch u.Path {
	case "/settings", "/admin", "/themes", "/activity", "/add-reader", "/epub", "/web/settings", "/web/work", "/web/match", "/web/metadata", "/web/art/search", "/web/art/save", "/web/epub", "/web/themes", "/web/install", "/web/users", "/web/change":
		return true
	}
	for _, prefix := range []string{"/edit/", "/convert/", "/book/", "/author/", "/covers/", "/portraits/"} {
		if id, ok := strings.CutPrefix(u.Path, prefix); ok {
			return keyPattern.MatchString(id)
		}
	}
	return false
}
