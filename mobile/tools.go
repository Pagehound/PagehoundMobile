package mobile

import (
	"errors"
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
	return c.reloadAfterSave()
}

func (c *Client) Server() string { return c.origin }

func (c *Client) allowedTarget(target string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := &c.shelf
	if target == "/upload" && s.PrivateLibrariesV1 {
		return s.Upload && !c.Offline()
	}
	if !s.NativeManage {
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

// ServerToolsTitle is shared by both mastheads. Each native route also
// validates its own current capability before issuing a request.
func (c *Client) ServerToolsTitle() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := &c.shelf
	if !s.NativeManage && !(s.PrivateLibrariesV1 && s.Upload) || c.Offline() || c.Closed() {
		return ""
	}
	if s.Admin {
		return "Administration"
	}
	if s.Upload || s.Convert || s.Install || s.Invite {
		return "Library tools"
	}
	return ""
}
