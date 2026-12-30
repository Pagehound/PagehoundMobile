package mobile

import (
	"encoding/json"
	"os"
)

// Account is the pre-capability store identity. Scope also distinguishes
// shared-only and negotiated snapshots. A pending place can return to the
// same account, generation and edition only, always for explicit review.
func (s *store) account() string {
	if s.Account != "" {
		return s.Account
	}
	return s.Scope
}

func (p localPlace) matches(b *edition) bool {
	return b != nil && b.Generation != "" && p.Generation == b.Generation
}

func (s *store) identifyPlaces() {
	for id, p := range s.Pending {
		if p.Generation == "" {
			p.Generation = s.Books[id].Book.Generation
			s.Pending[id] = p
		}
	}
}

// Keep no titles or media when the next login takes over this device. The
// login vault and saved editions are independent of these held observations.
// Explicit sign-out continues to erase the active account's pending places.
func heldPath(root, account string) string { return root + ".places-" + account }
func (s *store) pendingFile() string       { return heldPath(s.root, s.account()) }
func removeHeld(root, account string) error {
	if account == "" {
		return nil
	}
	if !hexDigest.MatchString(account) {
		return storageError
	}
	for _, suffix := range []string{"", ".new"} {
		if err := os.Remove(heldPath(root, account) + suffix); err != nil && !os.IsNotExist(err) {
			return storageError
		}
	}
	return nil
}
func (s *store) holdPlaces() error {
	if len(s.Pending) == 0 {
		return nil
	}
	s.identifyPlaces()
	path := s.pendingFile()
	if !hexDigest.MatchString(s.account()) || os.WriteFile(path+".new", []byte(encode(s.Pending)), 0600) != nil || os.Rename(path+".new", path) != nil {
		return storageError
	}
	return nil
}
func (s *store) reclaimPlaces() error {
	path := s.pendingFile()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || len(data) > 64<<20 || json.Unmarshal(data, &s.Pending) != nil || s.Pending == nil {
		return storageError
	}
	return nil
}
