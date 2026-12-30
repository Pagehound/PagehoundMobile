package mobile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRetryLabelNamesOnlyEditionsBeingShared(t *testing.T) {
	v := sharingReview{Action: "share", Name: "Household", Editions: []sharingEdition{
		{Title: "The\nOrchard", Status: "ready"},
		{Title: "Orchard Road", Status: "duplicate"},
	}}
	if got := v.retryLabel(); got != "sharing “The Orchard” with Household" {
		t.Fatal(got)
	}
	v.Editions = append(v.Editions, sharingEdition{Status: "ready", Title: "Next"})
	if got := v.retryLabel(); got != "sharing 2 editions with Household" {
		t.Fatal(got)
	}
}

type decisionTransport struct {
	t                        *testing.T
	reviews, chunks, cancels int
	duplicate, existing      bool
}

func (f *decisionTransport) filename() string {
	if f.duplicate {
		return "a.m4b" // same format as the readable Household recording
	}
	return "a.epub"
}

func (*decisionTransport) Cancel() {}
func (f *decisionTransport) Exchange(address, bearer, content, revision string, data []byte, limit int64) (*FileResponse, error) {
	r := &FileResponse{Code: 200}
	if bearer != "first" || revision != "" {
		f.t.Fatal("unexpected authorization")
	}
	switch strings.TrimPrefix(address, "https://test.invalid/v1/uploads") {
	case "":
		if !strings.Contains(string(data), `"library":"mine"`) {
			f.t.Fatal("bad initial destination")
		}
		r.Data = []byte(`{"id":"draft"}`)
	case "/draft/chunk/0":
		f.chunks++
		r.Code = 204
	case "/draft/check":
		r.Data = []byte(`{"library":"mine","title":"Story","author":"Alex","files":["` + f.filename() + `"]}`)
	case "/draft/review":
		var request review
		if json.Unmarshal(data, &request) != nil {
			f.t.Fatal("bad review")
		}
		f.reviews++
		result := fields{"decisionId": "dec", "library": request.Library, "title": strings.TrimSpace(request.Title), "author": request.Author, "restoring": false}
		match := fields{"library": "house", "name": "Household", "item": "a", "kind": "audio", "title": "Story", "author": "Alex", "duplicate": f.duplicate}
		if request.Library == "mine" {
			result["match"] = match
		}
		if f.existing {
			delete(result, "match")
			match["library"] = request.Library
			match["duplicate"] = true
			result["existing"] = match
		}
		r.Data = []byte(encode(result))
	case "/draft/cancel":
		f.cancels++
		r.Code = 204
	default:
		f.t.Fatal(address)
	}
	return r, nil
}

func staged(t *testing.T, c *Client, f *decisionTransport) *Upload {
	t.Helper()
	u := c.Uploader("/upload", f)
	if u == nil {
		t.Fatal("no uploader")
	}
	t.Cleanup(u.Close)
	if err := u.Begin(`[{"name":"`+f.filename()+`","size":2}]`, "mine", false); err != nil {
		t.Fatal(err)
	}
	if err := u.Feed([]byte("ab")); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Review(); err != nil {
		t.Fatal(err)
	}
	if u.Publish("Story", "Alex") == nil {
		t.Fatal("unreviewed publish")
	}
	return u
}

func TestPrivateDecisionRetryAfterRestart(t *testing.T) {
	var first string
	c, s := negotiated(t, func(path, body, token, _, _ string) (*Reply, error) {
		if path != "uploads/draft/publish" || token != "first" || first != "" {
			t.Fatal("unexpected automatic retry", path)
		}
		var v map[string]string
		var raw fields
		if json.Unmarshal([]byte(body), &raw) != nil {
			t.Fatal(body)
		}
		if raw["restoring"] != false {
			t.Fatal(body)
		}
		delete(raw, "restoring")
		if json.Unmarshal([]byte(encode(raw)), &v) != nil || v["action"] != "keep_private" || v["title"] != "Edited" || v["author"] != "Writer" || v["library"] != "mine" || v["decisionId"] != "dec" || len(v["operationId"]) != 36 {
			t.Fatal(body)
		}
		first = body
		return nil, offline
	})
	f := &decisionTransport{t: t}
	u := staged(t, c, f)
	if _, err := u.Decide("Story", "Alex", "house"); err != nil {
		t.Fatal(err)
	}
	if _, err := u.CommitDecision("dec", "keep_private"); err != denied {
		t.Fatal("wrong target", err)
	}
	if _, err := u.Decide(" Edited ", "Writer", "mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := u.CommitDecision("other", "share"); err != staleReview {
		t.Fatal(err)
	}
	if _, err := u.CommitDecision("dec", "keep_private"); err != pendingError {
		t.Fatal(err)
	}
	if _, err := u.CommitDecision("dec", "share"); err == nil {
		t.Fatal("changed decision after loss")
	}
	u.Close()
	if f.chunks != 1 || f.reviews != 2 || f.cancels != 0 {
		t.Fatal("unexpected retransmission or cancel", f)
	}
	c.Disconnect()
	tr := fixture(func(path, body, token, _, _ string) (*Reply, error) {
		switch path {
		case "info":
			return ok("{" + account + `,"privateLibrariesV1":true}`)
		case "catalog":
			return ok("{" + privateAccount + `,"snapshot":"new","items":[]}`)
		case "uploads/draft/publish":
			if body != first {
				t.Fatal("retry changed")
			}
			if token == "first" {
				return &Reply{Code: 401}, nil
			}
			return ok(`{"item":"published"}`)
		case "refresh":
			return ok("{" + privateAccount + `,"accessToken":"second","refreshToken":"new"}`)
		default:
			t.Fatal(path)
		}
		return nil, invalid
	})
	restored, err := Restore(s, tr)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Disconnect()
	if _, err = restored.OpenLibrary(); err != nil || restored.PendingDecision() == "" {
		t.Fatal(err)
	}
	if item, err := restored.RetryDecision(); err != nil || item != "published" || restored.PendingDecision() != "" {
		t.Fatal(item, err)
	}
	if _, err := restored.RetryDecision(); err == nil {
		t.Fatal("decision replayed")
	}
}

func TestExplicitUploadActionsAndStaleDecision(t *testing.T) {
	for _, action := range []string{"share", "open_shared", "publish", "existing"} {
		t.Run(action, func(t *testing.T) {
			calls := 0
			c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
				if path != "uploads/draft/publish" || !strings.Contains(body, `"action":"`+action+`"`) {
					t.Fatal(path, body)
				}
				calls++
				if calls == 1 {
					return &Reply{Code: 409}, nil
				}
				return ok(`{"item":"a"}`)
			})
			f := &decisionTransport{t: t, duplicate: action == "open_shared", existing: action == "existing"}
			u := staged(t, c, f)
			target := "mine"
			if action == "publish" {
				target = "house"
			}
			if _, err := u.Decide("Book", "Me", target); err != nil {
				t.Fatal(err)
			}
			if action == "existing" {
				if _, err := u.CommitDecision("dec", "keep_private"); err == nil || calls != 0 {
					t.Fatal("published duplicate")
				}
				return
			}
			if _, err := u.CommitDecision("dec", action); err != staleReview || c.PendingDecision() != "" {
				t.Fatal(err)
			}
			if _, err := u.CommitDecision("dec", action); err != staleReview || calls != 1 {
				t.Fatal(err)
			}
			if _, err := u.Decide("Book", "Me", target); err != nil {
				t.Fatal(err)
			}
			if _, err := u.CommitDecision("dec", action); err != nil || calls != 2 || f.chunks != 1 {
				t.Fatal(err)
			}
		})
	}
}

func TestSharePreviewBindsActionAndCover(t *testing.T) {
	var sent string
	c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
		switch path {
		case "sharing/e":
			return ok(`{"actions":["share","move_back","delete_private"]}`)
		case "sharing/preview":
			if body != `{"action":"share","library":"house","series":"p"}` {
				t.Fatal(body)
			}
			return ok(`{"decisionId":"preview","action":"share","library":"house","name":"Household","message":"Review this share.","canConfirm":true,"editions":[{"item":"e","title":"Public","author":"Reader","kind":"epub","status":"ready","audienceRevision":2,"bytes":1,"cover":"/v1/sharing/cover/e","metadata":{"language":"fr","translator":"A. Martin","abridged":true,"series":[{"name":"Field Notes","sequence":"2","id":"private-series-id"}]}}]}`)
		case "sharing/cover/e":
			return ok("embedded")
		case "sharing/confirm":
			if sent == "" {
				sent = body
				return nil, offline
			}
			if sent != body || !strings.Contains(body, `"decisionId":"preview"`) {
				t.Fatal("different replay")
			}
			return ok(`{"items":["e"],"action":"share","library":"house","skipped":[]}`)
		}
		t.Fatal(path)
		return nil, invalid
	})
	if actions, err := c.SharingActions("e"); err != nil || actions != `["share","delete_private"]` {
		t.Fatal(actions, err)
	}
	if _, err := c.PreviewSharing("share", "e", "p", "house"); err != invalid {
		t.Fatal("mixed selection")
	}
	preview, err := c.PreviewSharing("share", "", "p", "house")
	if err != nil || !strings.Contains(preview, `"Translator":"A. Martin"`) || !strings.Contains(preview, `"Sequence":"2"`) || strings.Contains(preview, "private-series-id") {
		t.Fatal("unexpected sharing metadata", preview, err)
	}
	if _, err := c.SharingCover("preview", "a"); err == nil {
		t.Fatal("unexpected cover")
	}
	if data, err := c.SharingCover("preview", "e"); err != nil || string(data) != "embedded" {
		t.Fatal(err)
	}
	if c.ConfirmSharing("bad") == nil || sent != "" {
		t.Fatal("unreviewed publication")
	}
	if c.ConfirmSharing("preview") != pendingError || c.ConfirmSharing("preview") == nil {
		t.Fatal("missing receipt protection")
	}
	if _, err := c.RetryDecision(); err != nil || c.PendingDecision() != "" {
		t.Fatal(err)
	}
}

type artworkTransport struct {
	t        *testing.T
	revision string
}

func (*artworkTransport) Cancel() {}
func (f *artworkTransport) Exchange(address, bearer, content, revision string, data []byte, limit int64) (*FileResponse, error) {
	if !strings.HasSuffix(address, "/v1/preview/covers/e") {
		f.t.Fatal(address)
	}
	f.revision = revision
	return &FileResponse{Code: 409}, nil
}

func TestMultipartUsesDisplayedAudienceToken(t *testing.T) {
	c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
		t.Fatal("refetched revision after picker opened", path)
		return nil, invalid
	})
	c.shelf.Metadata = true
	c.shelf.NativeManage = true
	if _, err := c.presentPanel("/covers/e", []byte(`{"revision":"opaque","sections":[]}`)); err != nil {
		t.Fatal(err)
	}
	if err := c.CloseTools(); err != nil {
		t.Fatal(err)
	}
	transport := &artworkTransport{t: t}
	u := c.Uploader("/covers/e", transport)
	defer u.Close()
	if err := u.Begin(`[{"name":"cover.png","size":2}]`, "", false); err != nil {
		t.Fatal(err)
	}
	if u.Feed([]byte("ab")) == nil || transport.revision != "opaque" {
		t.Fatal("unbound artwork")
	}
}

func TestPrivateOnlyUploaderCanOpenReadableDuplicate(t *testing.T) {
	calls := 0
	c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
		var req fields
		if path != "uploads/draft/publish" || json.Unmarshal([]byte(body), &req) != nil ||
			req["library"] != "mine" || req["action"] != "open_shared" || req["decisionId"] != "dec" {
			t.Fatal(path, body)
		}
		calls++
		return ok(`{"item":"a"}`)
	})
	// Read access to Household, but no permission to contribute there.
	c.shelf.UploadOptions.Destinations = []destination{c.shelf.UploadOptions.find("mine")}
	c.shelf.UploadOptions.DefaultPrivate = true
	f := &decisionTransport{t: t, duplicate: true}
	u := staged(t, c, f)
	preview, err := u.Decide("Story", "Alex", "mine")
	if err != nil || !strings.Contains(preview, `"Duplicate":true`) || !strings.Contains(preview, `"Library":"house"`) {
		t.Fatal(preview, err)
	}
	if _, err := u.CommitDecision("dec", "share"); err != denied || calls != 0 {
		t.Fatal("contribution allowed", err)
	}
	if item, err := u.CommitDecision("dec", "open_shared"); err != nil || item != "a" || calls != 1 || f.chunks != 1 {
		t.Fatal(item, err, calls)
	}
}

func TestDecisionRetryAfterAccessChange(t *testing.T) {
	var sent []string
	c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
		if path != "uploads/draft/publish" {
			t.Fatal(path)
		}
		sent = append(sent, body)
		if len(sent) == 1 {
			return nil, offline
		}
		return &Reply{Code: 403}, nil
	})
	u := staged(t, c, &decisionTransport{t: t})
	defer u.Close()
	if _, err := u.Decide("Story", "Alex", "mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := u.CommitDecision("dec", "keep_private"); err != pendingError {
		t.Fatal(err)
	}
	c.revokeAccess()
	if _, err := c.RetryDecision(); err != accessPending || c.PendingDecision() == "" || len(sent) != 1 {
		t.Fatal("local refusal discarded or resent a pending write", err)
	}
	c.revoked.Store(false)
	c.stale.Store(false)
	_, err := c.RetryDecision()
	if err == nil || !strings.Contains(err.Error(), "whether") || c.PendingDecision() != "" || !c.NeedsReload() ||
		len(sent) != 2 || sent[1] != sent[0] {
		t.Fatal("denied retry must refresh without claiming the change failed", err)
	}
}

func TestNoSharingDestination(t *testing.T) {
	c, _ := negotiated(t, func(path, body, _, _, _ string) (*Reply, error) {
		return ok(`{"actions":["share","delete_private"]}`)
	})
	c.shelf.UploadOptions.Destinations = []destination{{"mine", "Private", "private"}}
	if actions, err := c.SharingActions("e"); err != nil || actions != `["delete_private"]` {
		t.Fatal("only private deletion should be available", actions, err)
	}
}
