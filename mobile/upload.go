package mobile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/jpeg"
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

	"golang.org/x/net/html"
)

// FileTransport is a separate, cookie-jar-free Android HTTP client. It must
// return redirects to the caller and never add authentication or retry.
type FileTransport interface {
	Exchange(address, cookie, origin, csrf, contentType string, data []byte, limit int64) (*FileResponse, error)
	Cancel()
}
type FileResponse struct {
	Code              int
	Location, Cookies string
	Data              []byte
}
type uploadPart struct {
	Name string
	Size int64
}
type review struct {
	Title, Author string
	Files, Colors []string
	Restoring     bool
}

const chunk = 8 << 20

var fileError = errors.New("Choose a complete file of a supported type and size.")
var uploadError = errors.New("The transfer couldn’t be confirmed. Close and check the server before trying again.")

// Upload owns a single draft and a single scoped tools login. The UI supplies
// chunks serially on a worker. Stop can interrupt that worker at any time.
type Upload struct {
	mu                                  sync.Mutex
	owner                               *Client
	ctx                                 context.Context
	stop                                context.CancelFunc
	http                                *http.Client
	transport                           FileTransport
	target, ticket, cookie, csrf, draft string
	parts                               []uploadPart
	index                               int
	offset, sent                        int64
	result                              review
	form                                url.Values
	image                               []byte
	ready, terminal                     bool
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
func (c *Client) Uploader(target, ticket string, transport FileTransport) *Upload {
	if ticket != "" && !keyPattern.MatchString(ticket) || target == "" || c.FileTarget(c.origin+target) != target {
		return nil
	}
	ctx, cancel := context.WithCancel(c.ctx)
	return &Upload{owner: c, ctx: ctx, stop: cancel, target: target, ticket: ticket, transport: transport,
		http: &http.Client{Timeout: 15 * time.Minute, Transport: &http.Transport{DisableCompression: true, IdleConnTimeout: 15 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (u *Upload) exchange(ctx context.Context, route, content string, data []byte, limit int64) (*FileResponse, error) {
	if ctx.Err() != nil || u.owner.Closed() {
		return nil, expired
	}
	cookie, origin, csrf := u.cookie, "", ""
	if u.ticket != "" {
		cookie = "__Host-pagehound-open=" + u.ticket
		u.ticket = ""
	}
	if content != "" {
		origin = u.owner.origin
		if strings.HasPrefix(route, "/web/uploads") {
			csrf = u.csrf
		}
	}
	address := u.owner.origin + route
	if u.transport != nil {
		r, err := u.transport.Exchange(address, cookie, origin, csrf, content, data, limit)
		if err != nil || r == nil || int64(len(r.Data)) > limit {
			return nil, uploadError
		}
		return r, nil
	}
	method := "GET"
	if content != "" {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(data))
	if err != nil {
		return nil, invalid
	}
	req.Header.Set("Cookie", cookie)
	if content != "" {
		req.Header.Set("Content-Type", content)
		req.Header.Set("Origin", origin)
		if csrf != "" {
			req.Header.Set("X-Pagehound-Csrf", csrf)
		}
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
	return &FileResponse{res.StatusCode, res.Header.Get("Location"), strings.Join(res.Header.Values("Set-Cookie"), "\n"), body}, nil
}

func (u *Upload) send(route, content string, data []byte, expected int) (*FileResponse, error) {
	// A NAS may take minutes to inspect a multi-gigabyte recording. Keep
	// control requests short, but allow slow links and long server work.
	ctx := u.ctx
	if !strings.HasPrefix(route, "/web/uploads/") && !strings.HasPrefix(content, "multipart/form-data") {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
	}
	r, err := u.exchange(ctx, route, content, data, 2<<20)
	if err != nil {
		return nil, err
	}
	if r.Code != expected {
		switch r.Code {
		case 401, 403:
			return nil, errors.New("Server tools expired or access changed. Close and reopen them.")
		case 409:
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

func sessionCookie(r *FileResponse, target string) (string, error) {
	if r.Code != 303 || r.Location != target {
		return "", invalid
	}
	lines := strings.Split(r.Cookies, "\n")
	if len(lines) != 2 {
		return "", invalid
	}
	cleared, session := false, ""
	for _, line := range lines {
		c, err := http.ParseSetCookie(line)
		if err != nil || !c.Secure || !c.HttpOnly || c.Domain != "" || c.Path != "/" || c.SameSite != http.SameSiteLaxMode || !c.Expires.IsZero() || len(c.Unparsed) != 0 {
			return "", invalid
		}
		switch c.Name {
		case "__Host-pagehound-open":
			cleared = c.Value == "" && c.MaxAge < 0
		case "__Host-pagehound":
			if c.MaxAge == 0 && strings.HasPrefix(c.Value, "t-") && keyPattern.MatchString(c.Value) {
				session = c.Name + "=" + c.Value
			}
		}
	}
	if !cleared || session == "" {
		return "", invalid
	}
	return session, nil
}

// Parse inert, bounded server markup. Never follow a form action, link or
// image URL from the response. Only the fields on the exact form are used.
type serverForm struct {
	values url.Values
	colors []string
	title  string
}

func parseForm(body []byte, action string) (serverForm, error) {
	f := serverForm{values: url.Values{}}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return f, invalid
	}
	attr := func(n *html.Node, k string) string {
		for _, a := range n.Attr {
			if a.Key == k {
				return a.Val
			}
		}
		return ""
	}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "h1" && n.FirstChild != nil {
			f.title = n.FirstChild.Data
		}
		if n.Data == "div" && attr(n, "class") == "preview" && attr(n, "data-variant") != "" {
			f.colors = append(f.colors, strings.Fields(attr(n, "data-sample"))...)
		}
		if action == "/web/uploads" && n.Data == "div" && attr(n, "id") == "book-upload" {
			f.values.Add("csrf", attr(n, "data-csrf"))
		}
		if n.Data != "form" || attr(n, "action") != action || attr(n, "method") != "post" {
			continue
		}
		v := url.Values{}
		for child := range n.Descendants() {
			if child.Data == "input" && attr(child, "type") == "hidden" {
				v.Add(attr(child, "name"), attr(child, "value"))
			}
		}
		if action == "/web/art/save" && v.Get("nonce") == "" {
			continue
		}
		if len(f.values) > 0 {
			return f, invalid
		}
		f.values = v
	}
	for _, values := range f.values {
		if len(values) != 1 {
			return f, invalid
		}
	}
	if !keyPattern.MatchString(f.values.Get("csrf")) {
		return f, invalid
	}
	return f, nil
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
	// Mint just before exchange. The user may spend longer than the
	// 30-second ticket lifetime in a document picker.
	if u.ticket == "" {
		raw, err := u.owner.OpenTools(u.target)
		if err != nil {
			return err
		}
		var grant struct{ Ticket string }
		if json.Unmarshal([]byte(raw), &grant) != nil || grant.Ticket == "" {
			return invalid
		}
		u.ticket = grant.Ticket
	}
	r, err := u.send("/web/tools?target="+url.QueryEscape(u.target), "", nil, 303)
	if err != nil {
		return err
	}
	u.cookie, err = sessionCookie(r, u.target)
	if err != nil {
		return err
	}
	r, err = u.send(u.target, "", nil, 200)
	if err != nil {
		return err
	}
	action := "/web/art/upload" + u.target
	if u.target == "/themes" {
		action = "/web/import"
	} else if u.target == "/upload" {
		action = "/web/uploads"
	}
	f, err := parseForm(r.Data, action)
	if err != nil {
		return err
	}
	u.csrf = f.values.Get("csrf")
	if u.target != "/upload" {
		return nil
	}
	u.owner.mu.RLock()
	valid := slices.ContainsFunc(u.owner.shelf.Libraries, func(p person) bool { return p.ID == library })
	u.owner.mu.RUnlock()
	if !valid {
		return denied
	}
	files := []fields{}
	for _, p := range u.parts {
		files = append(files, fields{"name": p.Name, "size": p.Size})
	}
	r, err = u.send("/web/uploads", "application/json", []byte(encode(fields{"files": files, "library": library})), 200)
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
	if u.csrf == "" || u.terminal || u.index >= len(u.parts) {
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
		_, err = u.send("/web/uploads/"+u.draft+"/chunk/"+strconv.FormatInt(u.sent, 10), "application/octet-stream", data, 204)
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
	route, key, confirm := "/web/art/upload"+u.target, "file", "/web/art/save"
	if theme {
		route, key, confirm = "/web/import", "package", "/web/install"
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if w.WriteField("csrf", u.csrf) != nil {
		return invalid
	}
	part, err := w.CreateFormFile(key, name)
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
	status := 200
	if theme {
		status = 303
	}
	r, err := u.send(route, w.FormDataContentType(), buf.Bytes(), status)
	if err != nil {
		return err
	}
	var job string
	if theme {
		job = strings.TrimPrefix(r.Location, "/themes?job=")
		if r.Location != "/themes?job="+job || !keyPattern.MatchString(job) {
			return fileError
		}
		r, err = u.send("/themes?job="+job, "", nil, 200)
		if err != nil {
			return err
		}
	}
	f, err := parseForm(r.Data, confirm)
	if err != nil {
		return fileError
	}
	nonce := f.values.Get("nonce")
	if !keyPattern.MatchString(nonce) || f.values.Get("csrf") != u.csrf {
		return invalid
	}
	u.form = url.Values{"nonce": {nonce}, "csrf": {u.csrf}}
	u.result.Title = f.title
	if theme {
		if nonce != job || len(f.colors) < 6 || len(f.colors) > 32 {
			return invalid
		}
		for _, value := range f.colors {
			if !colorCode.MatchString(value) {
				return invalid
			}
		}
		u.result.Colors = f.colors
		return nil
	}
	kind, id, _ := strings.Cut(u.target[1:], "/")
	rev := f.values.Get("revision")
	if _, err := strconv.ParseUint(rev, 10, 63); err != nil || f.values.Get("item") != id || f.values.Get("kind") != kind {
		return invalid
	}
	u.form.Set("revision", rev)
	u.form.Set("kind", kind)
	u.form.Set("item", id)
	r, err = u.send("/web/art/image/"+nonce, "", nil, 200)
	if err != nil {
		return err
	}
	info, err := jpeg.DecodeConfig(bytes.NewReader(r.Data))
	if err != nil || info.Width > 4096 || info.Height > 4096 || info.Width*info.Height > 4000000 {
		return invalid
	}
	u.image = r.Data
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
		r, err := u.send("/web/uploads/"+u.draft+"/check", "application/octet-stream", nil, 200)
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
	if !u.ready || u.terminal {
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
		r, err := u.send("/web/uploads/"+u.draft+"/publish", "application/json", []byte(body), 200)
		if err != nil {
			return err
		}
		var result struct{ Item string }
		if json.Unmarshal(r.Data, &result) != nil || !keyPattern.MatchString(result.Item) {
			return uploadError
		}
		u.draft = ""
		return nil
	}
	route, expected := "/web/art/save", "/book/"+u.form.Get("item")
	if u.target == "/themes" {
		route, expected = "/web/install", "/settings?notice=installed"
	} else if u.form.Get("kind") == "portraits" {
		expected = "/author/" + u.form.Get("item")
	}
	r, err := u.send(route, "application/x-www-form-urlencoded", []byte(u.form.Encode()), 303)
	if err != nil {
		return err
	}
	if r.Location != expected {
		return errors.New("The preview expired, changed or duplicates an existing item. Check the server.")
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
	if u.draft != "" && u.cookie != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		u.exchange(ctx, "/web/uploads/"+u.draft+"/cancel", "application/octet-stream", nil, 4096)
	}
	u.http.CloseIdleConnections()
	u.draft = ""
	u.cookie = ""
	u.ticket = ""
	u.csrf = ""
	u.form = nil
	u.image = nil
}
