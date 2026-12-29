package mobile

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestBodylessActivity(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, err := io.ReadAll(r.Body)
		if err != nil || len(b) != 0 || r.Method != "POST" || r.URL.RequestURI() != activityRoute ||
			r.Header.Get("Content-Type") != "" || r.Header.Get("Authorization") != "Bearer first" {
			t.Error("wrong activity request")
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	c := testClient(t, nil)
	c.transport = nil
	c.origin = server.URL
	c.http = server.Client()
	if !c.NoteUse(true) {
		t.Fatal("missing foreground")
	}
	c.DrainUse()
	c.Disconnect()
	if calls.Load() != 1 || c.NoteUse(true) || c.FlushUse() {
		t.Fatal("late work")
	}
}

func TestReadingActivityIsEventDriven(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		c := testClient(t, func(path, body, token, _, _ string) (*Reply, error) {
			if path != "session/activity" || body != "" || token != "first" {
				t.Fatal("unexpected traffic", path)
			}
			calls++
			return ok(`{"ok":true}`)
		})
		if c.FlushUse() {
			t.Fatal("empty background")
		}
		if !c.NoteUse(true) {
			t.Fatal("foreground")
		}
		c.DrainUse()
		for range 1199 {
			time.Sleep(time.Second)
			if c.NoteUse(false) {
				c.DrainUse()
			}
		}
		if calls != 2 || !c.FlushUse() {
			t.Fatal("expected leading and one active interval", calls)
		}
		c.DrainUse()
		time.Sleep(91 * 24 * time.Hour)
		if calls != 3 || c.FlushUse() {
			t.Fatal("passive or duplicate activity", calls)
		}
	})
}

func TestIdleBackgroundDoesNotExtendSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		c := testClient(t, func(_, _, _, _, _ string) (*Reply, error) {
			calls++
			return ok(`{"ok":true}`)
		})
		if !c.NoteUse(true) {
			t.Fatal("foreground")
		}
		c.DrainUse()
		time.Sleep(time.Minute)
		if c.NoteUse(false) {
			t.Fatal("unexpected immediate send")
		}
		time.Sleep(24 * time.Hour)
		if c.FlushUse() {
			t.Fatal("credited a day of idle time")
		}
		if !c.NoteUse(true) {
			t.Fatal("new visit ignored")
		}
		// A worker suspended after scheduling must check freshness again.
		time.Sleep(useInterval)
		c.DrainUse()
		if calls != 1 || !c.NoteUse(false) {
			t.Fatal("late worker or lost new input", calls)
		}
		c.DrainUse()
		if calls != 2 || c.FlushUse() {
			t.Fatal("new input was not credited exactly once", calls)
		}
	})
}

func TestActivityDuringRequest(t *testing.T) {
	for _, route := range []string{"change", "playback/a/1", "session/activity"} {
		t.Run(route, func(t *testing.T) {
			for _, more := range []bool{false, true} {
				var calls atomic.Int32
				started, release := make(chan struct{}), make(chan struct{})
				c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
					if path == route && calls.Add(1) == 1 {
						close(started)
						<-release
					}
					switch path {
					case "change":
						return ok(`{"revision":1}`)
					case "playback/a/1":
						return &Reply{206, []byte("12"), "bytes 0-1/8", `"` + strings.Repeat("a", 64) + `"`}, nil
					}
					return ok(`{"ok":true}`)
				})
				testShelf(c)
				if !c.NoteUse(true) {
					t.Fatal("foreground")
				}
				done := make(chan error, 1)
				go func() {
					var err error
					switch route {
					case "change":
						_, err = c.submit(fields{"kind": "rating", "item": "a"})
					case "playback/a/1":
						_, err = c.Audio("a", "genA", 0, 0, 2)
					default:
						c.DrainUse()
					}
					done <- err
				}()
				<-started
				if more && (c.NoteUse(false) || c.FlushUse()) {
					t.Fatal("second concurrent worker")
				}
				close(release)
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				if route != "session/activity" {
					if c.use.credited != 1 {
						t.Fatal("missed qualifying operation")
					}
					c.DrainUse()
				}
				if c.use.latest != c.use.credited || c.FlushUse() {
					t.Fatal("lost or duplicated trailing input")
				}
				if route == "session/activity" && ((calls.Load() == 2) != more) {
					t.Fatal("unexpected trailing request", calls.Load())
				}
			}
		})
	}
}

func TestSessionActivityFailures(t *testing.T) {
	for _, mode := range []string{"old", "busy", "offline", "invalid", "rotate", "expired"} {
		t.Run(mode, func(t *testing.T) {
			var attempts, rotations int
			c := testClient(t, func(path, body, token, _, _ string) (*Reply, error) {
				if path == "refresh" {
					rotations++
					if mode == "expired" {
						return &Reply{Code: 401}, nil
					}
					return ok("{" + account + `,"accessToken":"second","refreshToken":"next"}`)
				}
				if path != "session/activity" || body != "" {
					t.Fatal("unexpected activity")
				}
				attempts++
				switch mode {
				case "old":
					return &Reply{Code: 404}, nil
				case "busy":
					return &Reply{Code: 503}, nil
				case "offline":
					return nil, offline
				case "invalid":
					return ok("{}")
				}
				if token == "first" {
					return &Reply{Code: 401}, nil
				}
				return ok(`{"ok":true}`)
			})
			if !c.NoteUse(true) {
				t.Fatal("foreground")
			}
			c.DrainUse()
			if c.Closed() != (mode == "expired") {
				t.Fatal("wrong session state")
			}
			switch mode {
			case "rotate":
				if attempts != 2 || rotations != 1 || c.FlushUse() {
					t.Fatal("failed retry")
				}
			case "expired":
				if rotations != 1 || c.NoteUse(true) {
					t.Fatal("wrong expiry")
				}
			case "old":
				if c.NoteUse(true) || c.FlushUse() {
					t.Fatal("repeated unsupported call")
				}
			default:
				if attempts != 1 || c.NoteUse(false) || !c.FlushUse() {
					t.Fatal("bad backoff")
				}
			}
		})
	}
}

func TestActivityRequiresOnlineClient(t *testing.T) {
	c := testClient(t, func(_, _, _, _, _ string) (*Reply, error) {
		t.Fatal("inactive session sent traffic")
		return nil, invalid
	})
	c.unverified.Store(true)
	if c.NoteUse(true) {
		t.Fatal("unverified session")
	}
	c.unverified.Store(false)
	c.cache.Store(&store{local: true})
	if c.NoteUse(true) || c.NoteUse(false) || c.FlushUse() {
		t.Fatal("offline activity")
	}
	c.cache.Store(nil)
	if !c.NoteUse(true) {
		t.Fatal("verified")
	}
	c.Disconnect()
	c.DrainUse()
}

func TestIsolatedSessionActivity(t *testing.T) {
	if os.Getenv("PAGEHOUND_ACTIVITY_FIXTURE") != "1" {
		t.Skip("requires the disposable rolling-session server")
	}
	c, err := Connect("127.0.0.1:29432", "reader", "synthetic-fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !c.NoteUse(true) {
		t.Fatal("no foreground request")
	}
	c.DrainUse()
	if c.use.credited != 1 || c.Closed() {
		t.Fatal("server did not accept zero-byte activity")
	}
}

func TestPassiveWorkDoesNotCountAsUsage(t *testing.T) {
	c := testClient(t, func(path, _, token, _, _ string) (*Reply, error) {
		switch path {
		case "catalog":
			if token == "first" {
				return &Reply{Code: 401}, nil
			}
			return catalogPage("book", "")
		case "refresh":
			return ok("{" + account + `,"accessToken":"second","refreshToken":"next"}`)
		case "files/book/1":
			return &Reply{206, []byte("x"), "bytes 0-0/1", `"` + strings.Repeat("0", 64) + `"`}, nil
		}
		t.Fatal("unexpected activity", path)
		return nil, invalid
	})
	// A service-only restore, hourly rotation and background download.
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	b, _ := c.item("book")
	if _, err := c.remoteRange(b, 0, 0, 1, "files"); err != nil {
		t.Fatal(err)
	}
	if c.FlushUse() || c.useSnapshot() != 0 {
		t.Fatal("passive work created activity")
	}
	// Download requests cannot consume real input either.
	if !c.NoteUse(true) {
		t.Fatal("foreground")
	}
	if _, err := c.remoteRange(b, 0, 0, 1, "files"); err != nil {
		t.Fatal(err)
	}
	if c.use.credited != 0 {
		t.Fatal("passive download consumed activity")
	}
	c.Disconnect()
}
