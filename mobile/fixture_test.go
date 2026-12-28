package mobile

import (
	"os"
	"testing"
)

// This test intentionally accepts only the loopback fixture, and is never
// run implicitly against a developer's configured server.
func TestIsolatedServer(t *testing.T) {
	if os.Getenv("PAGEHOUND_FIXTURE") != "1" {
		t.Skip("use the disposable Bracken fixture")
	}
	c, err := Connect("https://127.0.0.1:29432", "reader", "synthetic-fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.Reload(); err != nil {
		t.Fatal(err)
	}
	var e, a edition
	for _, b := range c.shelf.Items {
		if b.Title == "Bracken" {
			if b.Kind == "epub" {
				e = b
			} else {
				a = b
			}
		}
	}
	if e.ID == "" || a.ID == "" {
		t.Fatal("missing editions")
	}
	if _, err = c.Audio(a.ID, a.Generation, 0, 20, 14); err != nil {
		t.Fatal(err)
	}
	page, err := c.Section(e.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !c.hasMap(e.MapID) || c.Cue(a.ID, 9) != 2 {
		t.Fatal("missing map", page)
	}
	if _, ok := c.word(e, 0, 2); !ok {
		t.Fatal("missing anchor", page)
	}
	if err = c.Change(e.ID, "place", "consent", 0, 0, 2); err != nil {
		t.Fatal(err)
	}
	t.Log("verified range, section, server cue, and paired position")
}
