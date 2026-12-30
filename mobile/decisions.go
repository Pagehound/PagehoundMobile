package mobile

import (
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

var (
	quotaError       = errors.New("This file exceeds the size or storage limit. Check your private storage or choose another destination.")
	staleReview      = errors.New("The library changed. Review the destination again.")
	lostDestination  = errors.New("Your access changed. Choose an available destination.")
	pendingError     = errors.New("The result is unconfirmed. Retry the same choice or check your library.")
	draftExpired     = errors.New("This upload expired. Choose your files again.")
	duplicatePrivate = errors.New("A copy is already in Private.")
)

// Store the exact, already-confirmed request *before* sending it. A vault
// write is atomic with this login's credentials, including on token rotation.
// Never persist previews, choose another action, or retry in the background.
type pendingDecision struct {
	Draft, Body, Label string
}

func (c *Client) saveDecision(d *pendingDecision) error {
	c.auth.Lock()
	defer c.auth.Unlock()
	s := c.sessions
	if c.Closed() || !c.login.PrivateLibrariesV1 || s == nil {
		return vaultUnavailable
	}
	if d != nil && c.decision != nil {
		return pendingError
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner != c || !s.vault.StoreLogin(encode(savedLogin{c.origin, c.login, d})) {
		return storageError
	}
	c.decision = d
	return nil
}

func (c *Client) PendingDecision() string {
	c.auth.Lock()
	defer c.auth.Unlock()
	if c.decision == nil || c.Closed() {
		return ""
	}
	return "Retry " + c.decision.Label
}

func (c *Client) DiscardDecision() error {
	c.writes.Lock()
	defer c.writes.Unlock()
	return c.saveDecision(nil)
}

func (c *Client) RetryDecision() (string, error) {
	c.writes.Lock()
	defer c.writes.Unlock()
	c.auth.Lock()
	d := c.decision
	c.auth.Unlock()
	if d == nil {
		return "", staleReview
	}
	return c.submitDecision(d, true)
}

func (c *Client) submitDecision(d *pendingDecision, retry bool) (string, error) {
	if c.AccessChanged() {
		return "", accessPending
	}
	if c.Offline() || c.Closed() || !c.sessionInfo().PrivateLibrariesV1 {
		return "", onlineOnly
	}
	route := "/v1/sharing/confirm"
	if d.Draft != "" {
		if !keyPattern.MatchString(d.Draft) {
			return "", invalid
		}
		route = "/v1/uploads/" + d.Draft + "/publish"
	}
	r, err := c.request(route, d.Body, "", "", 1<<20)
	var reply struct {
		Item, Action, Library string
		Items                 []string
	}
	if err == nil {
		var want struct{ Action, Library string }
		if json.Unmarshal(r.Data, &reply) != nil || json.Unmarshal([]byte(d.Body), &want) != nil ||
			d.Draft != "" && !keyPattern.MatchString(reply.Item) ||
			d.Draft == "" && (reply.Action != want.Action || reply.Library != want.Library || len(reply.Items) == 0) {
			return "", pendingError
		}
		c.stale.Store(true)
		if d.Draft == "" && (reply.Action == "withdraw" || reply.Action == "delete_private") {
			c.revokeAccess()
		}
	} else if err == accessPending || err == onlineOnly {
		// No request reached the server. Keep the exact operation for later.
		return "", err
	} else if err == offline || err == invalid || err == cancelled {
		return "", pendingError
	} else if c.Closed() {
		return "", err
	}
	if e := c.saveDecision(nil); e != nil {
		return "", pendingError
	}
	if retry && err == denied {
		c.stale.Store(true)
		return "", errors.New("Pagehound couldn’t confirm whether the change was saved. Check your library.")
	}
	return reply.Item, decisionError(err, d.Draft != "")
}

func decisionError(err error, upload bool) error {
	switch err {
	case conflict, gone:
		return staleReview
	case denied:
		return lostDestination
	case missing:
		if upload {
			return draftExpired
		}
	}
	return err
}

type candidate struct {
	Library, Name, Kind, Title, Author, Item string
	Duplicate                                bool
}

func (m *candidate) valid() bool {
	return m != nil && keyPattern.MatchString(m.Item) && (m.Kind == "audio" || m.Kind == "epub") && m.Name != "" && m.Library != ""
}

func (u *Upload) RefreshOptions() (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.options == nil || u.terminal || u.ctx.Err() != nil {
		return "", denied
	}
	u.result.DecisionID = ""
	var account struct {
		advertised
		UploadOptions *uploadOptions
	}
	if err := u.owner.get("/v1/me", 1<<20, &account); err != nil {
		return "", err
	}
	if account.identity != u.owner.sessionInfo().identity || !account.PrivateLibrariesV1 || account.UploadOptions == nil || !account.UploadOptions.valid() {
		return "", invalid
	}
	u.options = account.UploadOptions
	return encode(u.options), nil
}

func (u *Upload) Decide(title, author, library string) (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.ready || u.terminal || u.options == nil || u.ctx.Err() != nil || u.owner.PendingDecision() != "" {
		return "", denied
	}
	u.result.DecisionID = ""
	if u.options.find(library).ID == "" {
		return "", lostDestination
	}
	if len(title)+len(author) > 16384 {
		return "", fileError
	}
	body := encode(fields{"title": title, "author": author, "library": library, "restoring": u.result.Restoring})
	r, err := u.send("/v1/uploads/"+u.draft+"/review", "application/json", []byte(body), 200)
	if err != nil {
		return "", err
	}
	var v review
	if json.Unmarshal(r.Data, &v) != nil || v.Library != library || (v.Existing == nil && v.DecisionID == "") {
		return "", invalid
	}
	if v.Existing != nil && (!v.Existing.valid() || !v.Existing.Duplicate || v.Existing.Library != library) {
		return "", invalid
	}
	if m := v.Match; m != nil && (!m.valid() || u.options.find(library).Visibility != "private" || m.Library == library || v.Existing != nil || v.Restoring) {
		return "", invalid
	}
	v.Files = u.result.Files
	u.result = v
	return encode(v), nil
}

func (u *Upload) CommitDecision(decisionID, action string) (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	c := u.owner
	c.writes.Lock()
	defer c.writes.Unlock()
	v := u.result
	if !u.ready || u.terminal || u.options == nil || u.ctx.Err() != nil || decisionID == "" || v.DecisionID != decisionID || strings.TrimSpace(v.Title) == "" || v.Existing != nil {
		return "", staleReview
	}
	dest := u.options.find(v.Library)
	var label string
	title := retryTitle(v.Title)
	switch {
	case dest.Visibility == "shared" && action == "publish":
		label = "adding " + title + " to " + dest.Name
	case dest.Visibility == "private" && action == "keep_private":
		label = "keeping " + title + " private"
	case dest.Visibility == "private" && v.Match != nil && action == "open_shared" && v.Match.Duplicate:
		label = "opening " + title + " in " + v.Match.Name
	case dest.Visibility == "private" && v.Match != nil && action == "share" && !v.Match.Duplicate && u.options.find(v.Match.Library).Visibility == "shared":
		label = "sharing " + title + " with " + v.Match.Name
	default:
		return "", denied
	}
	body := encode(fields{"title": v.Title, "author": v.Author, "restoring": v.Restoring, "library": v.Library, "action": action, "decisionId": decisionID, "operationId": uuid()})
	d := &pendingDecision{u.draft, body, label}
	if err := c.saveDecision(d); err != nil {
		return "", err
	}
	u.result.DecisionID = ""
	item, err := c.submitDecision(d, false)
	if err == nil || c.PendingDecision() != "" {
		// Closing the picker after an uncertain reply must not cancel the
		// very draft needed to replay the exact confirmed operation.
		u.terminal = true
		u.draft = ""
	}
	return item, err
}

// Only the embedded fields the server is about to publish belong in a
// sharing preview. Keep private catalog overrides and series IDs out.
type sharingMetadata struct {
	Language, Translator, Subtitle string
	Abridged                       bool
	Series                         []struct{ Name, Sequence string }
}

type sharingEdition struct {
	Metadata                                           *sharingMetadata
	Details                                            []string
	Item, Kind, Title, Author, Status, Existing, Cover string
	Bytes, AudienceRevision                            int64
}

func (m *sharingMetadata) details() []string {
	if m == nil {
		return nil
	}
	var lines []string
	if len(m.Series) > 0 {
		first := m.Series[0]
		if name := strings.TrimSpace(first.Name); name != "" {
			lines = append(lines, strings.TrimSpace(name+" "+strings.TrimSpace(first.Sequence)))
		}
	}
	if translator := strings.TrimSpace(m.Translator); translator != "" {
		lines = append(lines, "Translated by "+translator)
	}
	if m.Abridged {
		lines = append(lines, "Abridged")
	}
	return lines
}

type sharingReview struct {
	DecisionID, Action, Library, Name, Message string
	Editions                                   []sharingEdition
	CanConfirm                                 bool
}

func (c *Client) sharingEnabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return !c.Offline() && !c.Closed() && !c.AccessChanged() && c.shelf.PrivateLibrariesV1 && c.shelf.UploadOptions != nil && c.shelf.UploadOptions.Enabled
}

func (c *Client) SharingActions(item string) (string, error) {
	b, ok := c.item(item)
	if !ok || !c.sharingEnabled() {
		return "", denied
	}
	var out struct{ Actions []string }
	if err := c.get("/v1/sharing/"+item, 65536, &out); err != nil {
		return "", err
	}
	c.mu.RLock()
	shared := false
	if o := c.shelf.UploadOptions; o != nil && o.Enabled {
		for _, d := range o.Destinations {
			if d.Visibility == "shared" {
				shared = true
				break
			}
		}
	}
	c.mu.RUnlock()
	actions := []string{}
	for _, a := range out.Actions {
		if b.Visibility == "private" && (a == "delete_private" || a == "share" && shared) || b.Visibility == "shared" && (a == "move_back" || a == "withdraw") {
			actions = append(actions, a)
		}
	}
	return encode(actions), nil
}

func (c *Client) PreviewSharing(action, item, series, library string) (string, error) {
	c.writes.Lock()
	defer c.writes.Unlock()
	c.preview = nil
	if !c.sharingEnabled() || c.stale.Load() || c.PendingDecision() != "" {
		return "", denied
	}
	if (item == "") == (series == "") {
		return "", invalid
	}
	body := fields{"action": action}
	if item != "" {
		b, ok := c.item(item)
		if !ok || (b.Visibility == "private") != (action == "share" || action == "delete_private") {
			return "", denied
		}
		body["item"] = item
	} else {
		if action != "share" || strings.HasPrefix(series, "name:") {
			return "", invalid
		}
		body["series"] = series
	}
	switch action {
	case "share":
		c.mu.RLock()
		dest := c.shelf.UploadOptions.find(library)
		c.mu.RUnlock()
		if dest.Visibility != "shared" {
			return "", lostDestination
		}
		body["library"] = library
	case "move_back", "withdraw", "delete_private":
		if library != "" {
			return "", invalid
		}
	default:
		return "", invalid
	}
	r, err := c.request("/v1/sharing/preview", encode(body), "", "", 8<<20)
	if err == conflict && action == "move_back" {
		return "", duplicatePrivate
	}
	if err != nil {
		return "", decisionError(err, false)
	}
	var v sharingReview
	if json.Unmarshal(r.Data, &v) != nil || v.Action != action || v.Library == "" || library != "" && v.Library != library || v.DecisionID == "" || v.Name == "" || v.Message == "" || len(v.Editions) == 0 || item != "" && len(v.Editions) != 1 {
		return "", invalid
	}
	ready := false
	for i, e := range v.Editions {
		v.Editions[i].Details = e.Metadata.details()
		b, ok := c.item(e.Item)
		if !ok || item != "" && e.Item != item || b.Kind != e.Kind || b.AudienceRevision != e.AudienceRevision || action == "share" && b.Visibility != "private" {
			return "", staleReview
		}
		switch e.Status {
		case "ready":
			ready = true
		case "duplicate", "missing":
		default:
			return "", invalid
		}
	}
	v.CanConfirm = v.CanConfirm && ready
	c.preview = &v
	return encode(v), nil
}

// Keep the action identifiable after a restart without persisting the preview.
func retryTitle(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return "this edition"
	}
	runes := []rune(title)
	if len(runes) > 72 {
		title = string(runes[:71]) + "…"
	}
	return "“" + title + "”"
}

func (v sharingReview) retryLabel() string {
	var count int
	var title string
	for _, e := range v.Editions {
		if e.Status == "ready" {
			count++
			title = e.Title
		}
	}
	what := retryTitle(title)
	if count > 1 {
		what = strconv.Itoa(count) + " editions"
	}
	switch v.Action {
	case "share":
		return "sharing " + what + " with " + v.Name
	case "move_back":
		return "moving " + what + " back to Private"
	case "withdraw":
		return "withdrawing " + what + " from " + v.Name
	default:
		return "deleting " + what + " from Private"
	}
}

func (c *Client) ConfirmSharing(decisionID string) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	v := c.preview
	if !c.sharingEnabled() || c.stale.Load() || v == nil || v.DecisionID != decisionID || !v.CanConfirm {
		return staleReview
	}
	body := encode(fields{"operationId": uuid(), "decisionId": v.DecisionID, "action": v.Action, "library": v.Library})
	d := &pendingDecision{"", body, v.retryLabel()}
	if err := c.saveDecision(d); err != nil {
		return err
	}
	c.preview = nil
	_, err := c.submitDecision(d, false)
	return err
}

// Preview artwork can differ from the owner's current jacket. Fetch only
// the same-origin route allowed by this exact review. Do not cache it.
func (c *Client) SharingCover(decisionID, item string) ([]byte, error) {
	c.writes.Lock()
	v := c.preview
	c.writes.Unlock()
	if !c.sharingEnabled() || v == nil || v.DecisionID != decisionID || !keyPattern.MatchString(item) {
		return nil, denied
	}
	path := "/v1/covers/" + item
	if v.Action == "share" {
		path = "/v1/sharing/cover/" + item
	}
	for _, e := range v.Editions {
		if cover, err := url.PathUnescape(e.Cover); err == nil && e.Item == item && cover == path {
			r, err := c.request(path, "", "", "", 8<<20)
			if err != nil {
				return nil, err
			}
			return r.Data, nil
		}
	}
	return nil, missing
}
