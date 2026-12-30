package mobile

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestUploadBoundary(t *testing.T) {
	for _, v := range []uploadPart{{"title.epub", 0}, {"bad.mp3", -1}, {"../title.epub", 200}, {"large.epub", 129 << 20}, {"huge.m4a", 9 << 30}} {
		if validateFiles("/upload", []uploadPart{v}, false) == nil {
			t.Fatal(v)
		}
	}
}

type fakeUpload struct {
	t     *testing.T
	fail  string
	calls []string
}

func (f *fakeUpload) Cancel() {}
func (f *fakeUpload) Exchange(address, bearer, kind, revision string, data []byte, limit int64) (*FileResponse, error) {
	route := strings.TrimPrefix(address, "https://test.invalid")
	f.calls = append(f.calls, route)
	if bearer != "first" {
		f.t.Fatal("bearer")
	}
	if strings.HasSuffix(route, f.fail) {
		return nil, errors.New("response lost")
	}
	r := &FileResponse{Code: 200}
	switch route {
	case "/v1/uploads":
		r.Data = []byte(`{"id":"draft"}`)
	case "/v1/uploads/draft/chunk/0", "/v1/uploads/draft/chunk/8388608", "/v1/uploads/draft/chunk/8388611", "/v1/uploads/draft/cancel":
		r.Code = 204
	case "/v1/uploads/draft/check":
		r.Data = []byte(`{"files":["1.mp3","2.mp3"],"title":"","author":""}`)
	case "/v1/uploads/draft/publish":
		r.Data = []byte(`{"item":"item"}`)
	default:
		f.t.Fatal(route)
	}
	return r, nil
}
func TestUploadStreams(t *testing.T) {
	for _, failure := range []string{"none", "chunk/0", "publish", "cancel"} {
		c := testClient(t, nil)
		testShelf(c)
		c.shelf.NativeManage = true
		c.shelf.Upload = true
		c.shelf.Libraries = []destination{{ID: "one", Name: "Shelf"}}
		f := &fakeUpload{t: t, fail: failure}
		u := c.Uploader("/upload", f)
		if u == nil {
			t.Fatal("missing uploader")
		}
		if err := u.Begin(`[{"name":"1.mp3","size":8388611},{"name":"2.mp3","size":4}]`, "one", false); err != nil {
			t.Fatal(err)
		}
		if u.Feed([]byte{1}) == nil {
			t.Fatal("short chunk")
		}
		err := u.Feed(make([]byte, chunk))
		if failure == "chunk/0" {
			if err == nil || u.Feed(make([]byte, chunk)) == nil {
				t.Fatal("replayed chunk")
			}
		} else if failure == "cancel" {
			u.Stop()
			if u.Feed([]byte("123")) == nil {
				t.Fatal("continued transfer")
			}
		} else {
			if err != nil || u.Feed([]byte("123")) != nil || u.Feed([]byte("4567")) != nil || u.Feed([]byte("more")) == nil {
				t.Fatal("length mismatch", err)
			}
			if _, err := u.Review(); err != nil {
				t.Fatal(err)
			}
			if err := u.Publish("A book", ""); (err != nil) != (failure == "publish") || u.Publish("A book", "") == nil {
				t.Fatal("publish retry")
			}
		}
		u.Close()
		cancelled := f.calls[len(f.calls)-1] == "/v1/uploads/draft/cancel"
		if cancelled != (failure == "chunk/0" || failure == "cancel") || failure == "publish" && !c.NeedsReload() {
			t.Fatal(f.calls)
		}
	}
}
func TestIsolatedUploads(t *testing.T) {
	if os.Getenv("PAGEHOUND_LIBRARY_FIXTURE") != "1" {
		t.Skip("requires disposable rich library")
	}
	c, err := Connect("127.0.0.1:29432", "reader", "synthetic-fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.Reload(); err != nil {
		t.Fatal(err)
	}
	var b edition
	for _, v := range c.shelf.Items {
		if v.Title == "Hearth" {
			b = v
		}
	}
	shell := func(target, name string, data []byte, valid bool) {
		t.Helper()
		u := c.Uploader(target, nil)
		if u == nil {
			t.Fatal("not available")
		}
		defer func() {
			u.Close()
			if c.CloseTools() != nil || c.Reload() != nil {
				t.Fatal("teardown")
			}
		}()
		if err := u.Begin(encode([]uploadPart{{name, int64(len(data))}}), b.Library, true); err != nil {
			t.Fatal(target, "begin", err)
		}
		if err := u.Feed(data); err != nil {
			t.Fatal(target, "send", err)
		}
		v, err := u.Review()
		if (err == nil) != valid {
			t.Fatal(target, "review", err)
		}
		if valid && v == "" {
			t.Fatal("empty preview")
		}
	}
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 320, 490))
	for y := range 490 {
		for x := range 320 {
			img.Set(x, y, color.RGBA{90, 140, uint8(x), 255})
		}
	}
	png.Encode(&buf, img)
	shell("/covers/"+b.ID, "cover.png", buf.Bytes(), true)
	shell("/portraits/"+b.Contributors[0].ID, "photo.png", buf.Bytes(), true)
	shell("/themes", "light.json", []byte(fmt.Sprintf(`{"name":"%s","colors":{"editor.background":"#212830","editor.foreground":"#ffeecc","textLink.foreground":"#aaddff"}}`, uuid())), true)
	shell("/upload", "bad.epub", []byte("incomplete fixture"), false)
}

// Opt in to the wall-clock regression test for slow server-side inspection.
func TestSlowInspection(t *testing.T) {
	if os.Getenv("PAGEHOUND_SLOW_CHECK") != "1" {
		t.Skip("takes 92 seconds")
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.URL.Path != "/v1/uploads/slow/check" && r.URL.Path != "/v1/preview/themes") || r.Method != "POST" {
			t.Error("wrong check route")
			w.WriteHeader(400)
			return
		}
		select {
		case <-time.After(92 * time.Second):
			io.WriteString(w, "{}")
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	c := testClient(t, nil)
	testShelf(c)
	c.shelf.NativeManage = true
	c.shelf.Upload = true
	u := c.Uploader("/upload", nil)
	c.origin = srv.URL
	u.http.Transport = srv.Client().Transport
	defer u.Close()
	// Two independent transfers, one inspection and one multipart upload.
	theme := c.Uploader("/upload", nil)
	theme.http.Transport = srv.Client().Transport
	defer theme.Close()
	done := make(chan error, 1)
	go func() {
		_, err := theme.send("/v1/preview/themes", "multipart/form-data; boundary=sample", []byte("--sample--"), 200)
		done <- err
	}()
	if _, err := u.send("/v1/uploads/slow/check", "application/octet-stream", nil, 200); err != nil {
		t.Error(err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}
