package mobile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// LoginVault is implemented by the native Keychain / Keystore adapter.
// Load returns empty only for a missing record. Store("") removes the record.
// Never include exception text from the platform in a user-facing error.
type LoginVault interface {
	LoadLogin() (string, error)
	StoreLogin(record string) bool
	RefreshActivity(active bool)
}

type savedLogin struct {
	Origin   string
	Session  session
	Decision *pendingDecision `json:",omitempty"`
}

// Sessions is shared by every scene and media controller in one app process.
// Only its current owner may rotate or invalidate the saved login. Lock order
// is Client.auth, Sessions.mu, disk. No network operations under Sessions.mu.
type Sessions struct {
	vault   LoginVault
	dir     string
	mu      sync.Mutex
	owner   *Client
	account string // local storage scope retained through Forget until RemoveDownloads
	problem atomic.Bool
}

var vaultUnavailable = errors.New("Couldn’t open the saved sign-in. Unlock your device and try again.")

func NewSessions(vault LoginVault, dir string) *Sessions {
	return &Sessions{vault: vault, dir: dir}
}

// Restore reads local secure storage only. OpenLibrary performs the server
// check before any credentials are sent or any account data is published.
func Restore(s *Sessions, transport Transport) (*Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner != nil {
		return nil, vaultUnavailable
	}
	data, err := s.vault.LoadLogin()
	if err != nil {
		return nil, vaultUnavailable
	}
	if data == "" {
		return nil, nil
	}
	var saved savedLogin
	err = json.Unmarshal([]byte(data), &saved)
	base, originErr := origin(saved.Origin)
	a := saved.Session
	if err != nil || originErr != nil || base != saved.Origin || a.Product != "Pagehound" || a.Version != 1 || a.Instance == "" || a.Generation <= 0 || a.UserID == "" || a.AccessToken == "" || a.RefreshToken == "" {
		if !s.vault.StoreLogin("") {
			return nil, vaultUnavailable
		}
		return nil, nil
	}
	c := newClient(base, transport)
	c.login = a
	c.decision = saved.Decision
	c.sessions = s
	c.unverified.Store(true)
	s.owner = c
	s.account = a.identity.scope(base)
	return c, nil
}

func (c *Client) verifyServer() error {
	var id advertised
	if err := c.public("info", nil, &id); err != nil {
		return err
	}
	if id.Instance == "" || id.Version == 0 || id.Product == "" || id.Generation <= 0 {
		return invalid
	}
	expected := c.sessionInfo().identity
	id.UserID = expected.UserID
	if id.identity != expected {
		c.endSession()
		return expired
	}
	c.unverified.Store(false)
	if id.PrivateLibrariesV1 && !c.sessionInfo().PrivateLibrariesV1 {
		// A failed opt-in may have committed. Verify again on the next open,
		// never fall through to a shared catalog with an unknown scope.
		r, err := c.request("/v1/session/capabilities", `{"capabilities":["privateLibrariesV1"]}`, "", "", 1<<20)
		if err != nil {
			c.unverified.Store(true)
			return err
		}
		var account advertised
		if json.Unmarshal(r.Data, &account) != nil || account.identity != expected || !account.PrivateLibrariesV1 {
			c.endSession()
			return expired
		}
		c.auth.Lock()
		defer c.auth.Unlock()
		if c.Closed() {
			return cancelled
		}
		c.login.PrivateLibrariesV1 = true
		s := c.sessions
		s.mu.Lock()
		// What is saved has the old scope. Fence it before the new one is
		// saved, so a walk that fails now can't leave it open.
		if filepath.IsAbs(s.dir) {
			disk.Lock()
			loseLibrary(storeRoot(s.dir), c.login.identity.scope(c.origin), false)
			disk.Unlock()
		}
		s.saveLocked(c)
		s.mu.Unlock()
	} else if !id.PrivateLibrariesV1 && c.sessionInfo().PrivateLibrariesV1 {
		c.endSession()
		return expired
	}
	return nil
}

// Remember is called only after a new login has a complete decoded catalog
// and has taken ownership of this device's downloads.
func (s *Sessions) Remember(c *Client) {
	c.auth.Lock()
	defer c.auth.Unlock()
	if c.Closed() || c.login.RefreshToken == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c.sessions = s
	s.owner = c
	s.account = c.login.identity.scope(c.origin)
	s.saveLocked(c)
}

func (s *Sessions) saveLocked(c *Client) {
	if s.owner != c {
		return
	}
	data := encode(savedLogin{c.origin, c.login, c.decision})
	if s.vault.StoreLogin(data) || s.vault.StoreLogin(data) {
		s.problem.Store(false)
		return
	}
	// A rotated refresh token has no further use. Leave the live login usable.
	s.vault.StoreLogin("")
	s.problem.Store(true)
}

func (s *Sessions) SaveFailed() bool { return s.problem.Swap(false) }

// Forget fences late refresh responses before the interface confirms sign-out.
func (s *Sessions) Forget() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.vault.StoreLogin("") {
		return errors.New("Couldn’t remove your saved sign-in. Try signing out again.")
	}
	s.owner = nil
	s.problem.Store(false)
	return nil
}

// HasHeldPlaces lets the current reader confirm removal even after
// download permission was withdrawn and the offline catalog was purged.
func (s *Sessions) HasHeldPlaces() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.account == "" || !filepath.IsAbs(s.dir) {
		return false
	}
	disk.Lock()
	defer disk.Unlock()
	_, err := os.Stat(heldPath(storeRoot(s.dir), s.account))
	return !os.IsNotExist(err)
}

// RemoveDownloads is for a confirmed sign-out, even from the restore screen
// before a client owns the local library.
func (s *Sessions) RemoveDownloads() error {
	if !filepath.IsAbs(s.dir) {
		return storageError
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	disk.Lock()
	defer disk.Unlock()
	root := storeRoot(s.dir)
	waves := sweepWaves(root, "")
	if err := (&store{root: root}).purge(); waves != nil || err != nil {
		return storageError
	}
	if err := removeHeld(root, s.account); err != nil {
		return err
	}
	s.account = ""
	return nil
}

func (c *Client) invalidateLocked() {
	s := c.sessions
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner != c {
		return
	}
	// A cold restore may be rejected before EnableDownloads claims a cache.
	disk.Lock()
	account := c.login.identity.scope(c.origin)
	if local, err := readStore(s.dir); err == nil && local.account() == account {
		local.claim()
		local.lock()
	}
	c.listRound.Add(1)
	if filepath.IsAbs(s.dir) {
		loseLibrary(storeRoot(s.dir), account, true)
	}
	disk.Unlock()
	s.owner = nil
	if !s.vault.StoreLogin("") {
		s.problem.Store(true)
	}
}

func (who identity) scope(origin string) string {
	return hashName(encode([]any{origin, who.Instance, who.Generation, who.UserID}))
}
