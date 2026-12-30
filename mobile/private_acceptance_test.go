// Exercise the public API used by both native clients. All identities, files,
// transports and vaults in this suite belong to the test.
package mobile_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	ph "codes.noli/pagehound/mobile"
)

type object = map[string]any

func readJSON[T any](t *testing.T, raw string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

type memoryVault struct {
	record string
	full   bool
}

func (v *memoryVault) LoadLogin() (string, error) { return v.record, nil }
func (v *memoryVault) StoreLogin(s string) bool {
	if v.full {
		return false
	}
	v.record = s
	return true
}
func (*memoryVault) RefreshActivity(bool) {}

// The two native transports use separate request paths. Both must see the
// server-issued decision and the same saved operation on every retry.
type libraryFixture struct {
	t                      *testing.T
	vault                  memoryVault
	dir                    string
	items                  []object
	options                object
	check, review, preview object
	routes                 []string
	writes                 []string
	responses              []int
	override               func(string, string) *ph.Reply
	legacy                 bool
}

func newLibrary(t *testing.T) *libraryFixture {
	pair := func(id, kind, other, library, visibility string) object {
		return object{"id": id, "kind": kind, "generation": "gen-" + id, "title": "Far Sound", "author": "A. Bell", "libraryId": library, "visibility": visibility, "audienceRevision": 3, "pair": other,
			"seriesList": []object{{"id": "coast", "name": "Coast", "number": "1"}}, "genres": []string{"Travel"},
			"tracks": []object{{"bytes": 8, "sha256": strings.Repeat("a", 64), "seconds": 12}}}
	}
	text := pair("text", "epub", "sound", "mine", "private")
	text["tags"] = []string{"marginalia"}
	text["sharingActions"] = []string{"share", "delete_private"}
	audio := pair("sound", "audio", "text", "club", "shared")
	audio["narrators"] = []string{"River North"}
	audio["place"] = object{"seconds": 3, "updated": 11}
	return &libraryFixture{t: t, dir: t.TempDir(), items: []object{text, audio},
		options: object{"enabled": true, "defaultPrivate": true, "usedBytes": 8, "quotaBytes": 128, "destinations": []object{
			{"id": "club", "name": "Book club", "visibility": "shared"}, {"id": "mine", "name": "Private", "visibility": "private"}}},
		check: object{"library": "mine", "title": "Draft", "author": "A. Bell", "files": []string{"sound.epub"}},
		review: object{"library": "mine", "title": "Far Sound", "author": "A. Bell", "decisionId": "choice", "restoring": false,
			"match": object{"item": "sound", "library": "club", "name": "Book club", "kind": "audio", "title": "Far Sound", "author": "A. Bell"}},
		preview: object{"library": "club", "name": "Book club", "action": "share", "message": "Members can download these files.", "decisionId": "choice", "canConfirm": true,
			"editions": []object{{"item": "text", "kind": "epub", "title": "Far Sound", "author": "A. Bell", "audienceRevision": 3, "bytes": 8, "status": "ready"}}},
	}
}
func (f *libraryFixture) Cancel() {}
func (f *libraryFixture) Exchange(address, bearer, content, revision string, data []byte, limit int64) (*ph.FileResponse, error) {
	r, err := f.Fetch("POST", address, string(data), bearer, "", "", limit)
	if err != nil {
		return nil, err
	}
	return &ph.FileResponse{Code: r.Code, Data: r.Data}, nil
}
func response(v any) *ph.Reply {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return &ph.Reply{Code: 200, Data: data}
}
func (f *libraryFixture) account() object {
	v := object{"userId": "owner", "username": "owner", "product": "Pagehound", "instance": "fixture", "version": 1, "generation": 17, "download": true, "nativeManage": true, "upload": true, "metadata": true, "libraries": []object{{"id": "club", "name": "Book club"}}}
	if !f.legacy {
		v["privateLibrariesV1"] = true
		v["uploadOptions"] = f.options
	}
	return v
}
func (f *libraryFixture) catalog() object {
	a := f.account()
	a["items"] = f.items
	a["snapshot"] = "snap"
	a["collections"] = []object{{"id": "both", "name": "Weekend", "items": []string{"text", "sound"}}, {"id": "clublist", "name": "Committee", "items": []string{"sound"}, "shared": true}}
	return a
}
func (f *libraryFixture) Fetch(method, address, body, bearer, span, tag string, limit int64) (*ph.Reply, error) {
	t := f.t
	route := strings.TrimPrefix(address, "https://library.invalid/v1/")
	f.routes = append(f.routes, route)
	if f.override != nil {
		if v := f.override(route, body); v != nil {
			return v, nil
		}
	}
	a := f.account()
	switch route {
	case "info", "me", "session/capabilities":
		return response(a), nil
	case "session", "refresh":
		if route == "session" && strings.Contains(body, "privateLibrariesV1") == f.legacy {
			t.Fatal("wrong negotiated capabilities")
		}
		a["accessToken"] = "fixture"
		a["refreshToken"] = "renew"
		return response(a), nil
	case "catalog":
		return response(f.catalog()), nil
	case "uploads":
		return response(object{"id": "draft"}), nil
	case "uploads/draft/chunk/0", "uploads/draft/cancel":
		return &ph.Reply{Code: 204}, nil
	case "uploads/draft/check":
		return response(f.check), nil
	case "uploads/draft/review":
		v := readJSON[object](t, body)
		if v["library"] != f.review["library"] || v["title"] != "Far Sound" || v["author"] != "A. Bell" {
			t.Fatal("unexpected final review", v)
		}
		return response(f.review), nil
	case "sharing/preview":
		return response(f.preview), nil
	case "sharing/text":
		return response(object{"actions": []string{"share", "delete_private"}}), nil
	case "sharing/sound":
		return response(object{"actions": []string{"move_back", "withdraw"}}), nil
	case "uploads/draft/publish", "sharing/confirm":
		v := readJSON[object](t, body)
		op, ok := v["operationId"].(string)
		if method != "POST" || !ok || op == "" || !strings.Contains(f.vault.record, op) || v["decisionId"] != "choice" {
			t.Fatal("write without saved confirmation")
		}
		f.writes = append(f.writes, body)
		if len(f.responses) > 0 {
			code := f.responses[0]
			f.responses = f.responses[1:]
			if code == 0 {
				return nil, errors.New("reply lost")
			}
			return &ph.Reply{Code: code}, nil
		}
		if route == "sharing/confirm" {
			return response(object{"action": v["action"], "library": v["library"], "items": []string{"text"}}), nil
		}
		return response(object{"item": "added"}), nil
	default:
		t.Fatalf("unexpected request %s", route)
	}
	return nil, nil
}

func (f *libraryFixture) open(restore bool) *ph.Client {
	t := f.t
	t.Helper()
	s := ph.NewSessions(&f.vault, f.dir)
	var c *ph.Client
	var err error
	if restore {
		c, err = ph.Restore(s, f)
	} else {
		c, err = ph.Connect("library.invalid", "owner", "test", f)
	}
	if err != nil || c == nil {
		t.Fatal("login", err)
	}
	t.Cleanup(c.Disconnect)
	if view, err := c.OpenLibrary(); err != nil || view == "" {
		t.Fatal("open", err)
	}
	if err = c.EnableDownloads(f.dir); err != nil {
		t.Fatal(err)
	}
	if !restore {
		s.Remember(c)
	}
	return c
}

func TestPrivateScope(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(fmt.Sprintf("privateAudio=%t", reverse), func(t *testing.T) {
			f := newLibrary(t)
			if reverse {
				a, b := f.items[0], f.items[1]
				for _, k := range []string{"visibility", "libraryId", "sharingActions"} {
					a[k], b[k] = b[k], a[k]
				}
			}
			c := f.open(false)
			type tile struct {
				ID, Status, RecentID string
				Count                int
				Covers               []string
			}
			browse := func(kind, group, search, format, branch, scope string) []tile {
				return readJSON[[]tile](t, c.BrowseScoped(kind, group, search, format, "", "", branch, scope))
			}
			if rows := browse("Books", "", "", "", "", ""); len(rows) != 1 || rows[0].RecentID != "sound" {
				t.Fatal("unified pair", rows)
			}
			for _, b := range f.items {
				id, scope, branch := b["id"].(string), b["visibility"].(string), b["libraryId"].(string)
				hidden, missing, status := "River North", "missing_audio", "Not started"
				if id == "sound" {
					hidden, missing, status = "marginalia", "missing_epub", "In progress"
				}
				for _, q := range [][2]string{{"", scope}, {branch, ""}} {
					rows := browse("Books", "", "", missing, q[0], q[1])
					if len(rows) != 1 || rows[0].ID != id || rows[0].Status != status {
						t.Fatalf("scope %v: %+v", q, rows)
					}
					if len(browse("Books", "", hidden, "", q[0], q[1])) != 0 {
						t.Fatal("matched hidden metadata")
					}
					for _, kind := range []string{"Series", "Authors", "Genres", "Collections"} {
						groups := browse(kind, "", "", "", q[0], q[1])
						if len(groups) == 0 {
							t.Fatal("missing group", kind)
						}
						for _, g := range groups {
							if g.Count != 1 || !slices.Equal(g.Covers, []string{id}) {
								t.Fatal("wrong covers or count", kind, g)
							}
							rows = browse(kind, g.ID, "", "", q[0], q[1])
							if len(rows) != 1 || rows[0].ID != id {
								t.Fatal("wrong members", kind, rows)
							}
						}
					}
				}
				if c.RelatedScoped(b["pair"].(string), "", scope) != "[]" {
					t.Fatal("outside-scope related books")
				}
				if _, err := c.CoverScoped(b["pair"].(string), "", scope); err == nil {
					t.Fatal("hidden art")
				}
			}
			f.override = func(route, body string) *ph.Reply {
				if route == "covers/sound" {
					return &ph.Reply{Code: 404}
				}
				return nil
			}
			if _, err := c.CoverScoped("sound", "", f.items[1]["visibility"].(string)); err == nil {
				t.Fatal("private cover fallback")
			}
		})
	}
}

func (f *libraryFixture) draft(c *ph.Client, lib, name string) *ph.Upload {
	t := f.t
	t.Helper()
	u := c.Uploader("/upload", f)
	if u == nil {
		t.Fatal("no uploader")
	}
	t.Cleanup(u.Close)
	if err := u.Begin(fmt.Sprintf(`[{"name":%q,"size":3}]`, name), lib, false); err != nil {
		t.Fatal(err)
	}
	if err := u.Feed([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Review(); err != nil {
		t.Fatal(err)
	}
	if u.Publish("Far Sound", "A. Bell") == nil {
		t.Fatal("legacy publish after negotiation")
	}
	return u
}
func decide(t *testing.T, u *ph.Upload, lib string) object {
	t.Helper()
	v, err := u.Decide("Far Sound", "A. Bell", lib)
	if err != nil {
		t.Fatal(err)
	}
	return readJSON[object](t, v)
}

func TestPrivateUpload(t *testing.T) {
	for _, action := range []string{"keep_private", "share", "open_shared", "publish", "restore", "cancel", "existing", "lost access", "disabled"} {
		t.Run(action, func(t *testing.T) {
			f := newLibrary(t)
			lib, name := "mine", "sound.epub"
			switch action {
			case "share":
				name = "sound.mp3"
				f.review["match"].(object)["kind"] = "epub"
			case "open_shared":
				f.review["match"].(object)["duplicate"] = true
				f.review["match"].(object)["kind"] = "epub"
			case "disabled":
				f.options["enabled"] = false
				f.options["defaultPrivate"] = false
				f.options["destinations"] = f.options["destinations"].([]object)[:1]
				f.items = f.items[1:]
				f.items[0]["pair"] = ""
				lib = "club"
				f.check["library"] = lib
				f.review["library"] = lib
				delete(f.review, "match")
			case "lost access":
				f.check["library"] = nil
			case "existing":
				f.review["existing"] = object{"duplicate": true, "item": "text", "kind": "epub", "name": "Private", "library": "mine"}
				delete(f.review, "match")
			}
			c := f.open(false)
			u := f.draft(c, lib, name)
			if _, err := u.Decide("Far Sound", "A. Bell", ""); err == nil {
				t.Fatal("blank destination accepted")
			}
			if action == "lost access" {
				f.options["destinations"] = f.options["destinations"].([]object)[:1]
				if _, err := u.RefreshOptions(); err != nil {
					t.Fatal(err)
				}
				if _, err := u.Decide("Far Sound", "A. Bell", "mine"); err == nil || len(f.writes) != 0 {
					t.Fatal("lost destination reused")
				}
				return
			}
			f.review["decisionId"] = "old"
			decide(t, u, lib)
			if action == "publish" || action == "restore" {
				lib = "club"
				f.review["library"] = lib
				delete(f.review, "match")
				if action == "restore" {
					f.review["restoring"] = true
					f.review["title"] = "Original title"
				}
			}
			f.review["decisionId"] = "choice"
			v := decide(t, u, lib)
			if _, err := u.CommitDecision("old", "keep_private"); err == nil || len(f.writes) != 0 {
				t.Fatal("stale decision accepted")
			}
			if strings.Count(strings.Join(f.routes, " "), "/chunk/") != 1 {
				t.Fatal("retransmitted upload")
			}
			if action == "existing" || action == "cancel" {
				if action == "existing" {
					if _, err := u.CommitDecision("choice", "keep_private"); err == nil || v["Existing"] == nil {
						t.Fatal("duplicate published")
					}
				}
				u.Close()
				if !slices.Contains(f.routes, "uploads/draft/cancel") || len(f.writes) > 0 {
					t.Fatal("failed cancellation")
				}
				return
			}
			if action == "open_shared" {
				if _, err := u.CommitDecision("choice", "share"); err == nil {
					t.Fatal("shared duplicate")
				}
			}
			publish := action
			if action == "restore" || action == "disabled" {
				publish = "publish"
			}
			if id, err := u.CommitDecision("choice", publish); err != nil || id != "added" {
				t.Fatal(id, err)
			}
			if _, err := u.CommitDecision("choice", publish); err == nil || len(f.writes) != 1 {
				t.Fatal("repeated publish")
			}
			write := readJSON[object](t, f.writes[0])
			if write["library"] != lib || write["action"] != publish || write["restoring"] != f.review["restoring"] || write["title"] != f.review["title"] || write["author"] != "A. Bell" {
				t.Fatal("changed reviewed values", write)
			}
		})
	}
}

func prepareWrite(t *testing.T, f *libraryFixture, c *ph.Client, share bool) func() error {
	t.Helper()
	if share {
		if _, err := c.PreviewSharing("share", "text", "", "club"); err != nil {
			t.Fatal(err)
		}
		return func() error { return c.ConfirmSharing("choice") }
	}
	u := f.draft(c, "mine", "sound.epub")
	decide(t, u, "mine")
	return func() error { _, err := u.CommitDecision("choice", "keep_private"); u.Close(); return err }
}

func TestDirectWritesWithoutVisibleCompanion(t *testing.T) {
	for _, kind := range []string{"place", "rating"} {
		for _, paired := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/paired=%t", kind, paired), func(t *testing.T) {
				f := newLibrary(t)
				if !paired {
					f.items = f.items[1:]
					delete(f.items[0], "pair")
				}
				sent := false
				f.override = func(path, body string) *ph.Reply {
					if path != "change" {
						return nil
					}
					sent = true
					payload := readJSON[object](t, body)
					for _, field := range []string{"otherBase", "otherGeneration"} {
						if _, present := payload[field]; present != paired {
							t.Fatalf("%s present=%v for paired=%v", field, present, paired)
						}
					}
					if _, present := payload["consent"]; present {
						t.Fatal("unexpected pair consent")
					}
					return response(object{"revision": 1, "place": object{"seconds": 4, "revision": 1}})
				}
				if err := f.open(false).Change("sound", kind, "", 4, 0, 0); err != nil || !sent {
					t.Fatalf("direct %s sent=%v: %v", kind, sent, err)
				}
			})
		}
	}
}

func TestPrivateConfirmation(t *testing.T) {
	for _, share := range []bool{false, true} {
		for _, code := range []int{-1, 0, 401, 403, 404, 409, 410, 413, 426} {
			t.Run(fmt.Sprintf("share=%t/status=%d", share, code), func(t *testing.T) {
				f := newLibrary(t)
				c := f.open(false)
				send := prepareWrite(t, f, c, share)
				f.vault.full = code < 0
				f.responses = []int{code}
				err := send()
				if (err == nil) != (code == 401) {
					t.Fatal("unexpected confirmation result", err)
				}
				switch code {
				case -1:
					if len(f.writes) > 0 {
						t.Fatal("write without vault")
					}
				case 0:
					if c.PendingDecision() == "" || len(f.writes) != 1 || slices.Contains(f.routes, "uploads/draft/cancel") {
						t.Fatal("lost pending write")
					}
					c.Disconnect()
					next := f.open(true)
					if !strings.Contains(next.PendingDecision(), "Far Sound") || len(f.writes) != 1 {
						t.Fatal("lost or silently replayed operation")
					}
					if _, err = next.RetryDecision(); err != nil || next.PendingDecision() != "" {
						t.Fatal("retry", err)
					}
					fallthrough
				case 401:
					if len(f.writes) != 2 || f.writes[0] != f.writes[1] {
						t.Fatal("retry changed identity or input")
					}
				default:
					if _, err := c.RetryDecision(); err == nil || len(f.writes) != 1 || c.PendingDecision() != "" {
						t.Fatal("replayed rejected decision")
					}
				}
			})
		}
	}
}

func TestPrivateSharing(t *testing.T) {
	for _, action := range []string{"move_back", "withdraw", "delete_private", "share", "series", "blocked"} {
		t.Run(action, func(t *testing.T) {
			f := newLibrary(t)
			target, series, library := "text", "", ""
			edition := f.preview["editions"].([]object)[0]
			request := action
			switch action {
			case "move_back", "withdraw":
				target = "sound"
				edition["item"] = target
				edition["kind"] = "audio"
				if action == "move_back" {
					f.preview["library"] = "mine"
					f.preview["name"] = "Private"
				}
			case "delete_private":
				f.options["destinations"] = []object{}
				f.preview["library"] = "mine"
				f.preview["name"] = "Private"
			case "share", "series", "blocked":
				request = "share"
				library = "club"
				f.preview["canConfirm"] = action != "blocked"
				if action == "series" {
					target = ""
					series = "coast"
					for _, s := range []string{"missing", "duplicate"} {
						f.items = append(f.items, object{"id": s, "title": s, "generation": s, "libraryId": "mine", "kind": "epub", "visibility": "private", "audienceRevision": 1, "seriesList": []object{{"id": "coast", "name": "Coast"}}, "tracks": f.items[0]["tracks"]})
						f.preview["editions"] = append(f.preview["editions"].([]object), object{"item": s, "kind": "epub", "title": s, "audienceRevision": 1, "status": s, "existing": "archive"})
					}
				}
			}
			f.preview["action"] = request
			f.override = func(route, body string) *ph.Reply {
				if route == "sharing/preview" {
					q := readJSON[object](t, body)
					if q["action"] != request || (target == "" && (q["series"] != series || q["item"] != nil)) || (target != "" && (q["item"] != target || q["series"] != nil)) || q["items"] != nil {
						t.Fatal("unexpected selection", q)
					}
				}
				return nil
			}
			c := f.open(false)
			if _, err := c.PreviewSharing("share", "sound", "", "club"); err == nil {
				t.Fatal("attempted to share an already shared edition")
			}
			raw, err := c.PreviewSharing(request, target, series, library)
			if err != nil {
				t.Fatal(err)
			}
			if action == "series" && (!strings.Contains(raw, "duplicate") || !strings.Contains(raw, "missing")) {
				t.Fatal("skips lost")
			}
			if c.ConfirmSharing("wrong") == nil || len(f.writes) != 0 {
				t.Fatal("unconfirmed publication")
			}
			err = c.ConfirmSharing("choice")
			if action == "blocked" {
				if err == nil || len(f.writes) != 0 {
					t.Fatal("blocked preview committed")
				}
				return
			}
			if err != nil || c.ConfirmSharing("choice") == nil || len(f.writes) != 1 || !c.NeedsReload() {
				t.Fatal("confirmation", err)
			}
			req := readJSON[object](t, f.writes[0])
			if req["action"] != request || req["library"] != f.preview["library"] || len(req) != 4 {
				t.Fatal("unexpected confirmation", req)
			}
		})
	}
}

func TestMoveBackConflictNamesPrivateCopy(t *testing.T) {
	f := newLibrary(t)
	f.override = func(path, body string) *ph.Reply {
		if path == "sharing/preview" {
			return &ph.Reply{Code: 409}
		}
		return nil
	}
	c := f.open(false)
	if _, err := c.PreviewSharing("move_back", "sound", "", ""); err == nil || err.Error() != "A copy is already in Private." {
		t.Fatal(err)
	}
	if c.ConfirmSharing("choice") == nil || len(f.writes) != 0 {
		t.Fatal("conflict must never create a confirmation")
	}
}

func TestPrivatePreviewChanges(t *testing.T) {
	f := newLibrary(t)
	f.preview["editions"].([]object)[0]["metadata"] = object{
		"series":     []object{{"name": "Coast", "sequence": "2"}},
		"translator": "A. Bell", "abridged": true, "language": "fr",
	}
	f.preview["message"] = "Members can download these files. The audiobook will stay private."
	f.preview["impact"] = "This must not replace an unknown warning."
	c := f.open(false)
	raw, err := c.PreviewSharing("share", "text", "", "club")
	if err != nil {
		t.Fatal(err)
	}
	review := readJSON[object](t, raw)
	if !strings.Contains(raw, `"Details":["Coast 2","Translated by A. Bell","Abridged"]`) {
		t.Fatal("expected only relevant edition details")
	}
	if review["Message"] != f.preview["message"] || review["Impact"] != nil || !strings.Contains(raw, "A. Bell") || !strings.Contains(raw, "Abridged") {
		t.Fatal("missing inline warning or reviewed details")
	}
	if _, err := c.PreviewSharing("share", "text", "", "revoked"); err == nil {
		t.Fatal("accepted revoked library")
	}
	if c.ConfirmSharing("choice") == nil || len(f.writes) != 0 {
		t.Fatal("confirmed an earlier destination")
	}
}
