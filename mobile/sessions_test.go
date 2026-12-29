package mobile

import (
	"errors"
	"os"
	"strings"
	"testing"
)

type testVault struct {
	data              string
	unavailable, full bool
}

func (v *testVault) LoadLogin() (string, error) {
	if v.unavailable {
		return "", errors.New("platform detail")
	}
	return v.data, nil
}
func (v *testVault) StoreLogin(value string) bool {
	if v.unavailable || value != "" && v.full {
		return false
	}
	v.data = value
	return true
}
func (*testVault) RefreshActivity(bool) {}

func savedSession(t *testing.T) (*Sessions, *testVault) {
	t.Helper()
	c := testClient(t, nil)
	testShelf(c)
	v := &testVault{}
	s := NewSessions(v, t.TempDir())
	if err := c.EnableDownloads(s.dir); err != nil {
		t.Fatal(err)
	}
	s.Remember(c)
	if v.data == "" || strings.Contains(v.data, "fixture") {
		t.Fatal("wrong saved record")
	}
	c.Disconnect()
	return s, v
}

func TestSavedLoginLifecycle(t *testing.T) {
	s, v := savedSession(t)
	v.unavailable = true
	if c, err := Restore(s, nil); err != vaultUnavailable || c != nil || v.data == "" || s.Forget() == nil {
		t.Fatal("temporary storage failure")
	}
	v.unavailable = false
	for i := 0; i < 3; i++ {
		verified := false
		c, err := Restore(s, fixture(func(path, body, token, _, _ string) (*Reply, error) {
			switch path {
			case "info":
				if token != "" || body != "" {
					t.Fatal("credentials before validation")
				}
				verified = true
				return ok("{" + account + "}")
			case "catalog":
				if !verified {
					t.Fatal("preflight missing")
				}
				if token == "first" && i == 0 {
					return &Reply{Code: 401}, nil
				}
				if token != "second" {
					t.Fatal("stale access token")
				}
				return catalogPage("saved", "")
			case "refresh":
				if i != 0 || !strings.Contains(body, "rotate") {
					t.Fatal("reused refresh token")
				}
				return ok("{" + account + `,"accessToken":"second","refreshToken":"new"}`)
			}
			t.Fatal("unexpected request", path)
			return nil, invalid
		}))
		if c == nil || err != nil {
			t.Fatal(err)
		}
		if view, err := c.OpenLibrary(); err != nil || view == "" {
			t.Fatal(err)
		}
		c.Disconnect()
	}
	if s.Forget() != nil {
		t.Fatal("forget")
	}
	if c, err := Restore(s, nil); c != nil || err != nil {
		t.Fatal("restored after sign out")
	}
}

func TestRestoreFailures(t *testing.T) {
	for _, mode := range []string{"identity", "rejected", "proxy", "outage", "timeout", "wrongUser", "second401", "catalog"} {
		t.Run(mode, func(t *testing.T) {
			s, v := savedSession(t)
			c, err := Restore(s, fixture(func(route, _, token, _, _ string) (*Reply, error) {
				if route == "info" {
					if mode == "identity" {
						return ok("{" + strings.Replace(account, "test", "other", 1) + "}")
					}
					return ok("{" + account + "}")
				}
				if mode == "identity" {
					t.Fatal("credential sent to changed instance")
				}
				if route == "catalog" {
					if mode == "catalog" {
						return &Reply{Code: 503}, nil
					}
					if mode == "wrongUser" {
						return ok("{" + strings.Replace(account, "reader", "someone", 1) + "}")
					}
					return &Reply{Code: 401}, nil
				}
				if route != "refresh" {
					t.Fatal(route)
				}
				switch mode {
				case "second401":
					return ok("{" + account + `,"accessToken":"two","refreshToken":"new"}`)
				case "proxy":
					return &Reply{Code: 403}, nil
				case "timeout":
					return nil, offline
				case "outage":
					return &Reply{Code: 503}, nil
				}
				return &Reply{Code: 401}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = c.OpenLibrary(); err == nil {
				t.Fatal("unexpected load")
			}
			terminal := mode == "identity" || mode == "rejected" || mode == "second401" || mode == "wrongUser"
			local, e := readStore(s.dir)
			if e != nil || local.Locked != terminal || local.Scope == "" || c.Closed() != terminal || (v.data == "") != terminal {
				t.Fatal("incorrect invalidation", e)
			}
			c.Disconnect()
		})
	}
}

func TestRefreshAndExit(t *testing.T) {
	for _, mode := range []string{"forget", "detach", "full", "newOwner"} {
		t.Run(mode, func(t *testing.T) {
			s, v := savedSession(t)
			entered, finish := make(chan struct{}), make(chan struct{})
			c, err := Restore(s, fixture(func(path, _, _, _, _ string) (*Reply, error) {
				if path == "info" {
					return ok("{" + account + "}")
				}
				if path != "refresh" {
					t.Fatal(path)
				}
				close(entered)
				<-finish
				return ok("{" + account + `,"accessToken":"updated","refreshToken":"new"}`)
			}))
			if err != nil {
				t.Fatal(err)
			}
			if err := c.verifyServer(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- c.renew("first") }()
			<-entered
			detached := make(chan struct{})
			switch mode {
			case "forget":
				if s.Forget() != nil {
					t.Fatal("forget")
				}
			case "full":
				v.full = true
			case "detach":
				go func() { c.Disconnect(); close(detached) }()
				<-c.ctx.Done()
			case "newOwner":
				next := testClient(t, nil)
				testShelf(next)
				s.Remember(next)
			}
			close(finish)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if mode == "detach" {
				<-detached
			}
			if strings.Contains(v.data, "updated") != (mode == "detach") || (v.data == "") != (mode == "forget" || mode == "full") || s.SaveFailed() != (mode == "full") {
				t.Fatal("unexpected save after rotation")
			}
			if mode == "full" && c.sessionInfo().AccessToken != "updated" {
				t.Fatal("lost live session")
			}
			c.Disconnect()
		})
	}
}

func TestIsolatedReopen(t *testing.T) {
	if os.Getenv("PAGEHOUND_FIXTURE") != "1" {
		t.Skip("disposable fixture only")
	}
	s := NewSessions(&testVault{}, t.TempDir())
	c, err := Connect("127.0.0.1:29432", "reader", "synthetic-fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.OpenLibrary(); err != nil {
		t.Fatal(err)
	}
	if err = c.EnableDownloads(s.dir); err != nil {
		t.Fatal(err)
	}
	s.Remember(c)
	if err = c.renew(c.sessionInfo().AccessToken); err != nil {
		t.Fatal(err)
	}
	c.Disconnect()
	c, err = Restore(s, nil)
	if c == nil || err != nil {
		t.Fatal(err)
	}
	if _, err = c.OpenLibrary(); err != nil {
		t.Fatal(err)
	}
	if err = s.Forget(); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if c, err = Restore(s, nil); c != nil || err != nil {
		t.Fatal("unexpected restore")
	}
}

func TestUnverifiedNeverSendsCredentials(t *testing.T) {
	s, v := savedSession(t)
	c, err := Restore(s, fixture(func(path, body, token, _, _ string) (*Reply, error) {
		if path != "info" || token != "" || body != "" {
			t.Error("sent credentials without a verified server")
		}
		return ok("{}")
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.OpenLibrary(); err != invalid || v.data == "" {
		t.Fatal("temporary malformed response lost login")
	}
	if _, err = c.request("/v1/catalog", "", "", "", 128); err != invalid {
		t.Fatal(err)
	}
	if err = s.Forget(); err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func TestActiveLeaseSurvivesTransientAuthErrors(t *testing.T) {
	for _, mode := range []string{"proxy", "partialRefresh", "partialCatalog"} {
		t.Run(mode, func(t *testing.T) {
			c := testClient(t, func(path, _, _, _, _ string) (*Reply, error) {
				if path == "catalog" {
					if mode == "partialCatalog" {
						return ok("{}")
					}
					return &Reply{Code: 401}, nil
				}
				if path != "refresh" {
					t.Fatal(path)
				}
				if mode == "proxy" {
					return &Reply{Code: 403}, nil
				}
				return ok("{}")
			})
			testShelf(c)
			v := &testVault{}
			s := NewSessions(v, t.TempDir())
			if err := c.EnableDownloads(s.dir); err != nil {
				t.Fatal(err)
			}
			s.Remember(c)
			before := v.data
			want := invalid
			if mode == "proxy" {
				want = offline
			}
			if err := c.Reload(); err != want || c.Closed() || c.AccessEnded() || v.data != before || c.CheckAccess() != nil {
				t.Fatal("lost the live lease or login", err)
			}
		})
	}
}

func TestUncertainStorageNeedsConfirmation(t *testing.T) {
	dir := t.TempDir()
	if !MaySkipRemovalPrompt(dir) {
		t.Fatal("unexpected files")
	}
	if err := os.Mkdir(storeRoot(dir), 0700); err != nil {
		t.Fatal(err)
	}
	if MaySkipRemovalPrompt(dir) {
		t.Fatal("missing manifest")
	}
	if err := os.WriteFile(storeRoot(dir)+"/index", []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if MaySkipRemovalPrompt(dir) {
		t.Fatal("unreadable manifest")
	}
}

func TestSignOutAfterIdle(t *testing.T) {
	s, v := savedSession(t)
	calls := 0
	c, err := Restore(s, fixture(func(path, _, token, _, _ string) (*Reply, error) {
		if path == "info" {
			return ok("{" + account + "}")
		}
		calls++
		switch {
		case calls == 1 && path == "logout" && token == "first":
			return &Reply{Code: 401}, nil
		case calls == 2 && path == "refresh":
			return ok("{" + account + `,"accessToken":"second","refreshToken":"other"}`)
		case calls == 3 && path == "logout" && token == "second":
			return ok("{}")
		}
		t.Fatal("unexpected logout request", path)
		return nil, invalid
	}))
	if err != nil || c.verifyServer() != nil || s.Forget() != nil {
		t.Fatal("couldn't forget session")
	}
	c.Close()
	if calls != 3 || v.data != "" {
		t.Fatal("unexpected sign-out state")
	}
}
