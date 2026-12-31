// Package mobile implements the Pagehound v1 client.
// A Client belongs to one login and is never recycled.
package mobile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Android supplies its platform TLS transport. Apple uses Go's system verifier.
type Transport interface {
	Fetch(method, address, body, bearer, span, tag string, limit int64) (*Reply, error)
	Cancel()
}
type Reply struct {
	Code      int
	Data      []byte
	Span, Tag string
}

type identity struct {
	Product, Instance, UserID string
	Generation                int64
	Version                   int
}

func (id identity) complete() bool {
	return id.Product != "" && id.Version > 0 && id.Generation > 0 && id.Instance != "" && id.UserID != ""
}

type advertised struct {
	identity
	PrivateLibrariesV1 bool
}

type session struct {
	PrivateLibrariesV1 bool
	identity
	AccessToken, RefreshToken string
}
type Client struct {
	use                 activityMarks
	origin              string
	ctx                 context.Context
	stop                context.CancelFunc
	transport           Transport
	http                *http.Client
	auth                sync.Mutex
	login               session
	decision            *pendingDecision // guarded by auth and persisted with the login
	preview             *sharingReview   // guarded by writes
	revoked             atomic.Bool
	sessions            *Sessions
	unverified          atomic.Bool
	closed              atomic.Bool
	writes              sync.Mutex
	timeline            int64 // assigned while holding writes, scoped to this login
	mu                  sync.RWMutex
	shelf               library
	active              *cueMap
	stale               atomic.Bool
	rejected            map[string]bool // guarded by writes
	tools               management
	artTarget, artToken string // last displayed artwork panel, guarded by writes
	cache               atomic.Pointer[store]
	recovery            atomic.Pointer[store]
	failedPlaces        map[string]bool // guarded by mu, separate from durable pending places
	waves               waveMemory
	wavePaths           atomic.Int64 // rises when a waveform arrives by catalog delta
	copiesRevision      atomic.Int64 // rises when files become one book by catalog delta
	waveCheck           *waveCheckup // guarded by mu, cleared by a complete catalog
	waveRetries         atomic.Int64 // odd while a retry is on its way
	retrying            sync.Mutex   // one waveform retry at a time
	waveRoot, waveDir   string       // guarded by disk, valid while disk.waves names this client
	waveLogin           int          // guarded by disk, this client's number in disk.logins
	waveFull            bool         // guarded by disk, no room for background fetches
	local               bool         // opened without a connection, never changes
	leased              bool         // has a lease of its own, never changes
	leaseUntil          atomic.Int64
	leaseSeen           atomic.Int64
	refused             atomic.Bool
	answers             atomic.Int64
	sessionAccount      string // guarded by disk, set when this login attaches
	listScope           string // guarded by disk, what the saved list belongs to
	thumbs              thumbs
	accessRound         atomic.Int64 // rises with every revocation
	listRound           atomic.Int64 // rises with every complete catalog and revocation
	listDirty           atomic.Int64 // when the oldest unsaved change was made, or 0
	listCost            atomic.Int64
	listing             sync.Mutex
	work                sync.Mutex // one background transfer at a time
}

var (
	cancelled     = errors.New("Connection closed.")
	invalid       = errors.New("Pagehound returned unexpected data. Refresh the library.")
	offline       = errors.New("Couldn’t reach Pagehound. Check the server address and connection.")
	expired       = errors.New("Your session ended. Sign in again.")
	conflict      = errors.New("Your library changed. Refresh before trying again.")
	denied        = errors.New("You no longer have access. Refresh your library.")
	accessPending = errors.New("Refresh your library to check access before trying again.")
	missing       = errors.New("This edition is unavailable. Refresh your library.")
	gone          = errors.New("The library is still updating. Try again shortly.")
	keyPattern    = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
)

func origin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || (u.EscapedPath() != "" && u.EscapedPath() != "/") || strings.ContainsAny(raw, "?#\\%") {
		return "", errors.New("Enter the HTTPS address of your Pagehound server.")
	}
	return "https://" + u.Host, nil
}

func Connect(address, name, password string, transport Transport) (*Client, error) {
	base, err := origin(address)
	if err != nil {
		return nil, err
	}
	c := newClient(base, transport)
	if err = c.signIn(name, password); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}
func newClient(base string, transport Transport) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{origin: base, transport: transport, ctx: ctx, stop: cancel, http: &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 5, IdleConnTimeout: 45 * time.Second, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	return c
}
func (c *Client) signIn(name, password string) error {
	var id advertised
	if err := c.public("info", nil, &id); err != nil {
		return err
	}
	if id.Version != 1 || id.Product != "Pagehound" || id.Generation <= 0 || id.Instance == "" {
		return errors.New("This address needs a Pagehound v1 server.")
	}
	var s session
	body := fields{"username": strings.TrimSpace(name), "password": password}
	if id.PrivateLibrariesV1 {
		body["capabilities"] = []string{"privateLibrariesV1"}
	}
	err := c.public("session", body, &s)
	if err == expired {
		return errors.New("Check your username and password.")
	}
	if err != nil {
		return err
	}
	id.UserID = s.UserID
	if id.identity != s.identity || id.PrivateLibrariesV1 != s.PrivateLibrariesV1 || s.UserID == "" || s.AccessToken == "" || s.RefreshToken == "" {
		return invalid
	}
	c.login = s
	return nil
}
func (c *Client) public(route string, data any, out any) error {
	return c.publicContext(c.ctx, route, data, out)
}
func (c *Client) publicContext(ctx context.Context, route string, data any, out any) error {
	var body []byte
	if data != nil {
		body, _ = json.Marshal(data)
	}
	r, err := c.fetch(ctx, "/v1/"+route, string(body), "", "", "", 1<<20)
	if err != nil {
		return err
	}
	if json.Unmarshal(r.Data, out) != nil {
		return invalid
	}
	return nil
}
func (c *Client) Closed() bool { return c.closed.Load() }

// Answers counts what the server answered, so a start can tell a slow
// library from a server that isn't there.
func (c *Client) Answers() int64 { return c.answers.Load() }

// NeedsReload separates a stale or uncertain save from a local refusal such
// as asking for a matching passage inside a gap.
func (c *Client) NeedsReload() bool { return c.stale.Load() }

// Close revokes an online session. Disconnect only releases its resources.
func (c *Client) Close()      { c.close(true) }
func (c *Client) Disconnect() { c.close(false) }
func (c *Client) close(revoke bool) {
	if c.closed.Swap(true) {
		return
	}
	c.stop()
	// Let a single-use refresh finish saving before cancelling Android calls.
	c.auth.Lock()
	if s := c.sessions; s != nil {
		s.mu.Lock()
		if s.owner == c {
			s.owner = nil
		}
		s.mu.Unlock()
	}
	login := c.login
	c.login = session{}
	c.decision = nil
	c.auth.Unlock()
	if c.transport != nil {
		c.transport.Cancel()
	}
	c.mu.Lock()
	c.shelf = library{}
	c.active = nil
	c.mu.Unlock()
	disk.Lock()
	c.releaseWaves()
	disk.Unlock()
	if revoke && login.AccessToken != "" && !c.unverified.Load() {
		ctx, stop := context.WithTimeout(context.Background(), 4*time.Second)
		defer stop()
		if _, err := c.fetch(ctx, "/v1/logout", "{}", login.AccessToken, "", "", 1024); err == expired {
			// Sign-out can follow a long idle period. Revoke with a fresh bearer,
			// without ever publishing or saving the replacement session.
			if next, err := c.rotate(ctx, login); err == nil {
				c.fetch(ctx, "/v1/logout", "{}", next.AccessToken, "", "", 1024)
			}
		}
	}
	c.http.CloseIdleConnections()
}
func (c *Client) fetch(ctx context.Context, route, body, token, span, tag string, limit int64) (*Reply, error) {
	if ctx.Err() != nil {
		return nil, cancelled
	}
	if c.unverified.Load() && route != "/v1/info" {
		return nil, invalid
	}
	method := http.MethodGet
	if route == activityRoute {
		method = http.MethodPost
	} else if body != "" {
		method = http.MethodPost
		if route == "/v1/appearance" || route == "/v1/reading" {
			method = http.MethodPut
		}
	}
	address := c.origin + route
	var r *Reply
	if c.transport != nil {
		var err error
		r, err = c.transport.Fetch(method, address, body, token, span, tag, limit)
		if err != nil || r == nil {
			return nil, offline
		}
	} else {
		req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewBufferString(body))
		if err != nil {
			return nil, invalid
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if span != "" {
			req.Header.Set("Range", span)
			req.Header.Set("If-Range", tag)
		}
		client := *c.http
		if route == "/v1/manage" {
			client.Timeout = 15 * time.Minute
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, offline
		}
		defer resp.Body.Close()
		r = &Reply{Code: resp.StatusCode, Span: resp.Header.Get("Content-Range"), Tag: resp.Header.Get("ETag")}
		if (span == "" && r.Code == 200) || (span != "" && r.Code == 206) {
			if resp.ContentLength > limit {
				return nil, invalid
			}
			r.Data, err = io.ReadAll(io.LimitReader(resp.Body, limit+1))
			if err != nil {
				return nil, offline
			}
		}
	}
	if ctx.Err() != nil {
		return nil, cancelled
	}
	c.answers.Add(1)
	switch r.Code {
	case 200, 206:
		if (r.Code == 206) != (span != "") || int64(len(r.Data)) > limit {
			return nil, invalid
		}
		return r, nil
	case 401:
		return nil, expired
	case 403:
		return nil, denied
	case 426:
		return nil, upgrade
	case 400, 413, 422:
		if r.Code == 413 && (strings.HasPrefix(route, "/v1/sharing/") || strings.HasPrefix(route, "/v1/uploads/")) {
			return nil, quotaError
		}
		if strings.HasPrefix(route, "/v1/sharing/") || strings.HasPrefix(route, "/v1/uploads/") {
			return nil, fileError
		}
		if route == "/v1/manage" {
			return nil, errors.New("Check the values and file size, then reload to try again.")
		}
		return nil, invalid
	case 404, 405, 501:
		return nil, missing
	case 409:
		return nil, conflict
	case 410:
		return nil, gone
	case 429, 500, 502, 503, 504:
		return nil, offline
	}
	return nil, invalid
}
func (c *Client) sessionInfo() session { c.auth.Lock(); defer c.auth.Unlock(); return c.login }
func (c *Client) endSession() {
	c.auth.Lock()
	if !c.Closed() {
		c.invalidateLocked()
	}
	c.auth.Unlock()
	c.lockDownloads()
	c.Disconnect()
}

func (c *Client) rotate(ctx context.Context, previous session) (session, error) {
	var next session
	err := c.publicContext(ctx, "refresh", map[string]string{"refreshToken": previous.RefreshToken}, &next)
	// Pagehound uses 401 for rejected refreshes. A proxy 403 here says
	// nothing about access to the catalog or a specific downloaded file.
	if err == denied {
		return session{}, offline
	}
	if err != nil {
		return session{}, err
	}
	if !next.identity.complete() || next.AccessToken == "" || next.RefreshToken == "" {
		return session{}, invalid
	}
	if next.identity != previous.identity || previous.PrivateLibrariesV1 && !next.PrivateLibrariesV1 {
		return session{}, expired
	}
	return next, nil
}

func (c *Client) renew(token string) (err error) {
	c.auth.Lock()
	defer func() {
		if err == expired {
			c.invalidateLocked()
		}
		c.auth.Unlock()
		if err == expired {
			c.lockDownloads()
			c.Disconnect()
		}
	}()
	if c.Closed() {
		return cancelled
	}
	if token != c.login.AccessToken {
		return nil
	}
	if s := c.sessions; s != nil {
		s.vault.RefreshActivity(true)
		defer s.vault.RefreshActivity(false)
	}
	// A detach must not cancel a rotation the server may have committed.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	next, err := c.rotate(ctx, c.login)
	if err != nil {
		return err
	}
	c.login = next
	if s := c.sessions; s != nil {
		s.mu.Lock()
		s.saveLocked(c)
		s.mu.Unlock()
	}
	return nil
}
func (c *Client) request(route, body, span, tag string, limit int64) (*Reply, error) {
	checkAccess := !strings.HasPrefix(route, "/v1/catalog") && route != "/v1/session/capabilities"
	if checkAccess && c.AccessChanged() {
		return nil, accessPending
	}
	if c.Offline() {
		return nil, onlineOnly
	}
	token := c.sessionInfo().AccessToken
	r, err := c.fetch(c.ctx, route, body, token, span, tag, limit)
	if err == expired && !c.Closed() {
		if err = c.renew(token); err == nil {
			if checkAccess && c.AccessChanged() {
				return nil, accessPending
			}
			r, err = c.fetch(c.ctx, route, body, c.sessionInfo().AccessToken, span, tag, limit)
			if err == expired {
				c.endSession()
			}
		}
	}
	if err == denied || err == missing || err == gone {
		if strings.HasPrefix(route, "/v1/items/") || strings.HasPrefix(route, "/v1/files/") || strings.HasPrefix(route, "/v1/playback/") ||
			(err == denied || err == missing) && (route == "/v1/change" || strings.HasPrefix(route, "/v1/maps/")) ||
			err == denied && (strings.HasPrefix(route, "/v1/covers/") || strings.HasPrefix(route, "/v1/portraits/")) {
			c.revokeAccess()
		}
	}
	return r, err
}
func (c *Client) get(route string, limit int64, out any) error {
	r, err := c.request(route, "", "", "", limit)
	if err != nil {
		return err
	}
	if json.Unmarshal(r.Data, out) != nil {
		return invalid
	}
	return nil
}

func (c *Client) Cover(id string) ([]byte, error) {
	return c.CoverScoped(id, "", "")
}

func (c *Client) CoverScoped(id, branch, scope string) ([]byte, error) {
	return c.cover(id, true, branch, scope)
}
func (c *Client) cover(id string, allowSaved bool, branch, scope string) ([]byte, error) {
	b, ok := c.item(id)
	if !ok || !b.inScope(branch, scope) {
		return nil, missing
	}
	if c.Offline() {
		return c.keptCover(id, branch, scope)
	}
	key := c.coverIdentity(id)
	from, data, err := c.fetchCover(id, branch, scope)
	switch {
	case err == nil:
		c.keepThumb(id, key, from, data)
	case err == missing && (b.Pair == "" || branch == "" && scope == ""):
		c.keepThumb(id, key, "", nil)
	case err == offline && allowSaved:
		if kept, readErr := c.keptCover(id, branch, scope); readErr == nil {
			return kept, nil
		}
	}
	return data, err
}

// From is the edition that the picture belongs to.
func (c *Client) fetchCover(id, branch, scope string) (from string, data []byte, err error) {
	b, ok := c.item(id)
	if !ok {
		return "", nil, missing
	}
	r, err := c.request("/v1/covers/"+id, "", "", "", 8<<20)
	if err == nil {
		return id, r.Data, nil
	}
	if mate, ok := c.item(b.Pair); err == missing && b.Kind == "audio" && ok && mate.inScope(branch, scope) {
		if r, err = c.request("/v1/covers/"+b.Pair, "", "", "", 8<<20); err == nil {
			return b.Pair, r.Data, nil
		}
	}
	return "", nil, err
}

// Read a bounded window, always addressed using the authorized catalog.
func (c *Client) Audio(id, generation string, index int, start, size int64) ([]byte, error) {
	b, ok := c.item(id)
	if !ok || b.Kind != "audio" || b.Generation != generation || index < 0 || index >= len(b.Tracks) {
		return nil, missing
	}
	return c.window(b, index, start, size)
}
func (c *Client) window(b edition, index int, start, size int64) ([]byte, error) {
	if c.local && !b.Stored {
		return nil, connectFirst
	}
	t := b.Tracks[index]
	if start < 0 || start >= t.Bytes || size < 1 || size > 512<<10 {
		return nil, invalid
	}
	size = min(size, t.Bytes-start)
	if data, err := c.localRange(b, index, start, size); data != nil || err != nil {
		return data, err
	}
	route := "playback"
	if b.Kind == "epub" {
		route = "files"
	}
	return c.remoteRange(b, index, start, size, route)
}
func (c *Client) remoteRange(b edition, index int, start, size int64, route string) ([]byte, error) {
	t := b.Tracks[index]
	path := fmt.Sprintf("/v1/%s/%s/%d", route, b.ID, index+1)
	span := fmt.Sprintf("%d-%d", start, start+size-1)
	tag := "\"" + t.SHA256 + "\""
	var through uint64
	if route == "playback" {
		through = c.useSnapshot()
	}
	r, err := c.request(path, "", "bytes="+span, tag, size)
	if err != nil {
		return nil, err
	}
	if r.Span != fmt.Sprintf("bytes %s/%d", span, t.Bytes) || r.Tag != tag || int64(len(r.Data)) != size {
		return nil, invalid
	}
	if through != 0 {
		c.creditUse(through)
	}
	return r.Data, nil
}
