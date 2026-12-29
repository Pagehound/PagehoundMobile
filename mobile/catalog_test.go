package mobile

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func catalogPage(id, cursor string) (*Reply, error) {
	return ok(fmt.Sprintf(`{%s,"cursor":%q,"snapshot":"s","items":[{"kind":"epub","id":%q,"generation":"x","tracks":[{"sha256":"%s","bytes":1}]}]}`, account, cursor, id, strings.Repeat("0", 64)))
}

func TestCatalogEventuallyStable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var attempt int
		var c *Client
		c = testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
			if c.shelf.Items != nil {
				t.Fatal("partial publication")
			}
			if path == "catalog" {
				attempt++
				return catalogPage(fmt.Sprint("before", attempt), "next")
			}
			if path != "catalog?cursor=next" {
				t.Fatal(path)
			}
			switch attempt {
			case 1:
				return &Reply{Code: 410}, nil
			case 2:
				return ok(`{` + account + `,"snapshot":"s","libraries":[{"id":"new"}]}`)
			case 3:
				return ok(`{` + account + `,"snapshot":"different"}`)
			default:
				return catalogPage("last", "")
			}
		})
		start := time.Now()
		view, err := c.OpenLibrary()
		if err != nil || view == "" || time.Since(start) != 2100*time.Millisecond || attempt != 4 || len(c.shelf.Items) != 2 || c.shelf.find("before4") == nil || c.shelf.find("last") == nil {
			t.Fatal(attempt, err, view)
		}
	})
}

func TestCatalogRetrySession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls int
		c := testClient(t, func(path, _, token, _, _ string) (*Reply, error) {
			calls++
			if calls <= 5 {
				return &Reply{Code: 410}, nil
			}
			switch {
			case calls == 6 && token == "first":
				return &Reply{Code: 401}, nil
			case calls == 7 && path == "refresh":
				return ok(`{` + account + `,"accessToken":"second","refreshToken":"new"}`)
			case calls == 8 && path == "catalog" && token == "second":
				return ok(`{` + account + `,"snapshot":"s","items":[]}`)
			}
			t.Fatal(path, calls)
			return nil, nil
		})
		start := time.Now()
		if view, err := c.OpenLibrary(); err != nil || view != "" || c.Closed() || calls != 5 || time.Since(start) != 4500*time.Millisecond {
			t.Fatal("busy", err, calls)
		}
		if view, err := c.OpenLibrary(); err != nil || view == "" || c.Closed() || calls != 8 {
			t.Fatal("retry", err, calls)
		}
	})
}

func TestCatalogSavedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var puts, reads int
		c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
			switch path {
			case "reading":
				puts++
				return ok("{}")
			case "catalog":
				reads++
				return &Reply{Code: 410}, nil
			default:
				t.Fatal(path)
				return nil, nil
			}
		})
		testShelf(c)
		if err := c.SaveReading("old", "apart", true); err != savedBusy || !c.NeedsReload() || puts != 1 || reads != 5 {
			t.Fatal(err, puts, reads)
		}
		if err := c.Playback("a", 0, 3, ""); err != conflict {
			t.Fatal("playback while stale", err)
		}
	})
}

func TestCatalogSignOut(t *testing.T) {
	for _, inRequest := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			var calls int
			release := make(chan struct{})
			c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
				calls++
				if inRequest {
					<-release
					return catalogPage("ignored", "")
				}
				return &Reply{Code: 410}, nil
			})
			done := make(chan error, 1)
			start := time.Now()
			go func() { _, err := c.OpenLibrary(); done <- err }()
			synctest.Wait()
			c.Close()
			close(release)
			if err := <-done; err != cancelled || time.Since(start) != 0 || calls != 1 || len(c.shelf.Items) != 0 {
				t.Fatal(inRequest, err, calls)
			}
		})
	}
}

func TestCatalogSlowAndInvalid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
			calls++
			switch calls {
			case 1:
				time.Sleep(15 * time.Second)
				return &Reply{Code: 410}, nil
			case 2:
				return ok(`{` + account + `,"items":[]}`)
			default:
				return ok(`{` + strings.Replace(account, "reader", "other", 1) + `,"snapshot":"s"}`)
			}
		})
		if view, err := c.OpenLibrary(); err != nil || view != "" || calls != 1 {
			t.Fatal(err, calls)
		}
		if _, err := c.OpenLibrary(); err != invalid || calls != 2 {
			t.Fatal(err, calls)
		}
		if _, err := c.OpenLibrary(); err != expired || !c.Closed() {
			t.Fatal(err)
		}
	})
}
