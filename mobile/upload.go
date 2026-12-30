package mobile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// FileTransport is a separate, cookie-jar-free Android HTTP client. It must
// return redirects to the caller and never add authentication or retry.
type FileTransport interface {
	Exchange(address, bearer, contentType, revision string, data []byte, limit int64) (*FileResponse, error)
	Cancel()
}
type FileResponse struct {
	Code int

	Data []byte
}
type uploadPart struct {
	Name string
	Size int64
}
type review struct {
	Library, DecisionID string
	Existing, Match     *candidate
	Title, Author       string
	Files, Colors       []string
	Restoring           bool
}

const chunk = 8 << 20

var fileError = errors.New("Choose a complete file of a supported type and size.")
var uploadError = errors.New("The transfer couldn’t be confirmed. Close and check the server before trying again.")

// Upload owns a single draft and its bounded transport. The UI supplies
// chunks serially on a worker. Stop can interrupt that worker at any time.
type Upload struct {
	mu              sync.Mutex
	owner           *Client
	ctx             context.Context
	stop            context.CancelFunc
	http            *http.Client
	transport       FileTransport
	target, draft   string
	options         *uploadOptions
	revision        string
	parts           []uploadPart
	index           int
	offset, sent    int64
	result          review
	form            []byte
	image           []byte
	ready, terminal bool
}

func (c *Client) FileTarget(address string) string {
	u, err := url.Parse(address)
	if err != nil || c.Closed() || !strings.HasPrefix(address, c.origin+"/") || u.RawPath != "" || !c.allowedTarget(u.Path) {
		return ""
	}
	switch {
	case u.Path == "/themes", u.Path == "/upload", strings.HasPrefix(u.Path, "/covers/"), strings.HasPrefix(u.Path, "/portraits/"):
		return u.Path
	}
	return ""
}
func (c *Client) Uploader(target string, transport FileTransport) *Upload {
	if target == "" || c.FileTarget(c.origin+target) != target {
		return nil
	}
	ctx, cancel := context.WithCancel(c.ctx)
	return &Upload{owner: c, ctx: ctx, stop: cancel, target: target, transport: transport,
		http: &http.Client{Timeout: 15 * time.Minute, Transport: &http.Transport{DisableCompression: true, IdleConnTimeout: 15 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (u *Upload) exchange(ctx context.Context, route, content string, data []byte, limit int64) (*FileResponse, error) {
	if ctx.Err() != nil || u.owner.Closed() {
		return nil, expired
	}
	token := u.owner.sessionInfo().AccessToken
	if token == "" {
		return nil, expired
	}
	address := u.owner.origin + route
	revision := ""
	if strings.HasPrefix(route, "/v1/preview/") {
		revision = u.revision
	}
	if u.transport != nil {
		r, err := u.transport.Exchange(address, token, content, revision, data, limit)
		if err != nil || r == nil || int64(len(r.Data)) > limit {
			return nil, uploadError
		}
		return r, nil
	}
	req, err := http.NewRequestWithContext(ctx, "POST", address, bytes.NewReader(data))
	if err != nil {
		return nil, invalid
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", content)
	if revision != "" {
		req.Header.Set("X-Pagehound-Revision", revision)
	}
	res, err := u.http.Do(req)
	if err != nil {
		return nil, uploadError
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(body)) > limit || len(res.Header.Values("Location")) > 1 {
		return nil, uploadError
	}
	return &FileResponse{res.StatusCode, body}, nil
}

func (u *Upload) send(route, content string, data []byte, expected int) (*FileResponse, error) {
	token := u.owner.sessionInfo().AccessToken
	r, err := u.exchange(u.ctx, route, content, data, 8<<20)
	if err != nil {
		return nil, err
	}
	if r.Code == 401 {
		if err = u.owner.renew(token); err != nil {
			return nil, err
		}
		r, err = u.exchange(u.ctx, route, content, data, 8<<20)
		if err != nil {
			return nil, err
		}
	}
	if r.Code != expected {
		switch r.Code {
		case 401:
			u.owner.endSession()
			return nil, expired
		case 403:
			if u.options != nil {
				return nil, lostDestination
			}
			return nil, denied
		case 413:
			return nil, quotaError
		case 404, 410:
			return nil, draftExpired
		case 426:
			return nil, upgrade
		case 409:
			if u.options != nil {
				return nil, staleReview
			}
			return nil, errors.New("This edition already exists or the draft changed. Check your library.")
		case 400, 422, 406, 424:
			return nil, fileError
		case 429:
			return nil, errors.New("The server is busy. Check for an unfinished upload.")
		}
		return nil, uploadError
	}
	return r, nil
}

func validateFiles(target string, parts []uploadPart, licensed bool) error {
	if len(parts) < 1 || len(parts) > 512 || target != "/upload" && len(parts) != 1 {
		return fileError
	}
	seen := map[string]bool{}
	var total int64
	for _, p := range parts {
		name := fold(p.Name)
		if name == "" || seen[name] || len(p.Name) > 255 || strings.ContainsAny(p.Name, "/\\\"") || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 || p.Size <= 0 || p.Size > 8<<30-total {
			return fileError
		}
		seen[name] = true
		total += p.Size
		ext := path.Ext(name)
		switch target {
		case "/upload":
			if !slices.Contains([]string{".mp3", ".m4a", ".m4b", ".epub"}, ext) || ext != ".mp3" && len(parts) > 1 || ext == ".epub" && p.Size > 128<<20 {
				return fileError
			}
		case "/themes":
			if !licensed || p.Size > chunk || !slices.Contains([]string{".vsix", ".json", ".jsonc"}, ext) {
				return fileError
			}
		default:
			if p.Size > chunk || !slices.Contains([]string{".png", ".jpg", ".jpeg", ".webp"}, ext) {
				return fileError
			}
		}
	}
	return nil
}
func (u *Upload) Begin(manifest, library string, licensed bool) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.terminal || u.ctx.Err() != nil || u.parts != nil || len(manifest) > 512<<10 || json.Unmarshal([]byte(manifest), &u.parts) != nil {
		return fileError
	}
	if err := validateFiles(u.target, u.parts, licensed); err != nil {
		return err
	}
	u.owner.writes.Lock()
	defer u.owner.writes.Unlock()
	if !u.owner.allowedTarget(u.target) || u.owner.stale.Swap(true) {
		return denied
	}
	if u.target != "/upload" {
		if u.owner.sessionInfo().PrivateLibrariesV1 && u.target != "/themes" {
			// The native picker replaces the displayed editor, clearing its
			// action handles. Keep that panel's audience token through the
			// handoff instead of silently refreshing it after a move.
			if u.owner.artTarget == u.target {
				u.revision = u.owner.artToken
				u.owner.artTarget, u.owner.artToken = "", ""
				if u.revision == "" {
					return staleReview
				}
				return nil
			}
			area, id := resource(u.target)
			r, err := u.owner.request("/v1/manage", encode(fields{"area": area, "id": id}), "", "", 8<<20)
			if err != nil {
				return err
			}
			var p panel
			if json.Unmarshal(r.Data, &p) != nil || p.Revision == "" {
				return invalid
			}
			u.revision = p.Revision
		}
		return nil
	}
	u.owner.mu.RLock()
	valid := slices.ContainsFunc(u.owner.shelf.Libraries, func(p destination) bool { return p.ID == library })
	if u.owner.shelf.PrivateLibrariesV1 {
		u.options = u.owner.shelf.UploadOptions
		valid = u.options.find(library).ID != ""
	}
	u.owner.mu.RUnlock()
	if u.owner.PendingDecision() != "" {
		return pendingError
	}
	if !valid {
		return denied
	}
	files := []fields{}
	for _, p := range u.parts {
		files = append(files, fields{"name": p.Name, "size": p.Size})
	}
	r, err := u.send("/v1/uploads", "application/json", []byte(encode(fields{"files": files, "library": library})), 200)
	if err != nil {
		return err
	}
	var d struct{ ID string }
	if json.Unmarshal(r.Data, &d) != nil || !keyPattern.MatchString(d.ID) {
		return invalid
	}
	u.draft = d.ID
	return nil
}

func (u *Upload) Feed(data []byte) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.ctx.Err() != nil || u.terminal || u.index >= len(u.parts) {
		return invalid
	}
	p := u.parts[u.index]
	n := int64(len(data))
	if n != min(p.Size-u.offset, int64(chunk)) {
		return fileError
	}
	var err error
	if u.target == "/upload" {
		if u.draft == "" {
			return invalid
		}
		_, err = u.send("/v1/uploads/"+u.draft+"/chunk/"+strconv.FormatInt(u.sent, 10), "application/octet-stream", data, 204)
	} else {
		err = u.preview(data, p.Name)
	}
	if err != nil {
		u.terminal = true
		return err
	}
	u.sent += n
	u.offset += n
	if u.offset == p.Size {
		u.offset = 0
		u.index++
	}
	return nil
}

var colorCode = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func (u *Upload) preview(data []byte, name string) error {
	theme := u.target == "/themes"
	route := "/v1/preview" + u.target
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		return invalid
	}
	if _, err := part.Write(data); err != nil {
		return invalid
	}
	if theme && w.WriteField("licensed", "on") != nil {
		return denied
	}
	if w.Close() != nil {
		return invalid
	}
	r, err := u.send(route, w.FormDataContentType(), buf.Bytes(), 200)
	if err != nil {
		return err
	}
	var p panel
	if json.Unmarshal(r.Data, &p) != nil || len(p.Sections) != 1 || len(p.Sections[0].Actions) != 1 {
		return invalid
	}
	a := p.Sections[0].Actions[0]
	area, id := resource(u.target)
	if !a.valid(area) || !keyPattern.MatchString(a.Values["nonce"]) || len(a.Fields) > 0 {
		return invalid
	}
	u.result.Title = p.Title
	if theme {
		if a.ID != "install" || len(a.Colors) < 6 {
			return invalid
		}
		u.result.Colors = a.Colors
	} else {
		if a.ID != "save" || a.Image != a.Values["nonce"] {
			return invalid
		}
		u.image, err = u.owner.artwork(a.Image)
		if err != nil {
			return err
		}
	}
	body := fields{"area": area, "action": a.ID, "values": a.Values, "revision": p.Revision}
	if id != "" {
		body["id"] = id
	}
	u.form = []byte(encode(body))
	return nil
}
func (u *Upload) Image() []byte { u.mu.Lock(); defer u.mu.Unlock(); return u.image }
func (u *Upload) Review() (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.terminal || u.index == 0 || u.index != len(u.parts) || u.ready {
		return "", fileError
	}
	if u.target == "/upload" {
		r, err := u.send("/v1/uploads/"+u.draft+"/check", "application/octet-stream", nil, 200)
		if err != nil {
			return "", err
		}
		if json.Unmarshal(r.Data, &u.result) != nil || len(u.result.Files) != len(u.parts) {
			return "", invalid
		}
	} else if u.form == nil {
		return "", invalid
	}
	u.ready = true
	return encode(u.result), nil
}
func (u *Upload) Publish(title, author string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.ready || u.terminal || u.options != nil {
		return invalid
	}
	u.terminal = true
	if u.target == "/upload" {
		if u.result.Restoring {
			title, author = u.result.Title, u.result.Author
		}
		if strings.TrimSpace(title) == "" || len(title)+len(author) > 16384 {
			return fileError
		}
		body := encode(fields{"title": title, "author": author, "restoring": u.result.Restoring})
		r, err := u.send("/v1/uploads/"+u.draft+"/publish", "application/json", []byte(body), 200)
		if err != nil {
			if err == uploadError {
				// Legacy servers have no operation receipt to retry. Never
				// cancel a draft while publication may still be in flight.
				u.draft = ""
			}
			return err
		}
		u.draft = ""
		var result struct{ Item string }
		if json.Unmarshal(r.Data, &result) != nil || !keyPattern.MatchString(result.Item) {
			return uploadError
		}
		return nil
	}
	r, err := u.send("/v1/manage", "application/json", u.form, 200)
	if err != nil {
		return err
	}
	var p panel
	if json.Unmarshal(r.Data, &p) != nil || !p.Changed {
		return uploadError
	}
	return nil
}

// Stop is nonblocking. Close waits for the worker and best-effort cancellation.
func (u *Upload) Stop() {
	u.stop()
	if u.transport != nil {
		u.transport.Cancel()
	}
}
func (u *Upload) Close() {
	u.Stop()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.terminal = true
	if u.draft != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		u.exchange(ctx, "/v1/uploads/"+u.draft+"/cancel", "application/octet-stream", nil, 4096)
	}
	u.http.CloseIdleConnections()
	u.draft = ""
	u.form = nil
	u.image = nil
}
