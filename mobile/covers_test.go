package mobile

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"slices"
	"testing"
	"time"
)

func picture(w, h int, shade uint8) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = shade
		if i%4 == 3 && shade > 0 {
			m.Pix[i] = 255 // only 0 is transparent
		}
	}
	var out bytes.Buffer
	png.Encode(&out, m)
	return out.Bytes()
}

func thumbsSaved(c *Client) {
	for c.thumbs.pending.Load() > 0 {
		time.Sleep(time.Millisecond)
	}
}

func shadeOf(t *testing.T, data []byte) uint8 {
	t.Helper()
	m, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return color.GrayModel.Convert(m.At(m.Bounds().Dx()/2, m.Bounds().Dy()/2)).(color.Gray).Y
}

func TestShrinkCover(t *testing.T) {
	for _, test := range []struct{ w, h, outW, outH int }{
		{1000, 1500, 480, 720}, {1200, 1200, 480, 480}, {300, 400, 300, 400}, {5000, 500, 480, 48}, {4000, 4000, 480, 480}, {1, 4000, 1, 720},
	} {
		m, err := jpeg.Decode(bytes.NewReader(shrink(picture(test.w, test.h, 255))))
		if err != nil || m.Bounds().Dx() != test.outW || m.Bounds().Dy() != test.outH {
			t.Fatal(test, m, err)
		}
	}
	// A 1 x 1 lossless WebP.
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if shrink(webp) == nil {
		t.Fatal("WebP")
	}
	// Only the header of a huge picture is read.
	huge := picture(1, 1, 0)
	copy(huge[16:], []byte{0, 0, 0x40, 0, 0, 0, 0x40, 0})
	for _, bad := range [][]byte{nil, []byte("text"), picture(600, 600, 9)[:300], huge} {
		if shrink(bad) != nil {
			t.Fatal("read a picture that can't be used")
		}
	}
	// Transparent pixels must not turn black.
	if shade := shadeOf(t, shrink(picture(40, 40, 0))); shade < 250 {
		t.Fatal(shade)
	}
}

func TestSavedCoversOffline(t *testing.T) {
	for _, downloads := range []bool{true, false} {
		shade, requests := uint8(200), 0
		dir := t.TempDir()
		c, _ := listedClient(t, dir, downloads, func(path, _, _, _, _ string) (*Reply, error) {
			requests++
			switch path {
			case "covers/e":
				return ok(string(picture(900, 1200, shade)))
			case "covers/secret":
				return ok(string(picture(700, 700, 90)))
			}
			return &Reply{Code: 404}, nil
		})
		load := func(id, branch, scope string) {
			t.Helper()
			if _, err := c.CoverScoped(id, branch, scope); err != nil {
				t.Fatal(err)
			}
			thumbsSaved(c)
		}
		load("e", "", "")
		load("a", "", "") // has none of its own
		files := func() []os.DirEntry { files, _ := os.ReadDir(c.thumbDir()); return files }
		if len(files()) != 2 {
			t.Fatal(files())
		}
		// An unchanged source isn't written again, a changed one is.
		stamp := func() (when []time.Time) {
			for _, f := range files() {
				st, _ := f.Info()
				when = append(when, st.ModTime())
			}
			return when
		}
		before := stamp()
		load("e", "", "")
		if !slices.Equal(before, stamp()) {
			t.Fatal("wrote an unchanged cover")
		}
		shade = 120
		load("e", "", "")
		if slices.Equal(before, stamp()) || len(files()) != 2 {
			t.Fatal("kept an old cover")
		}
		c.Disconnect()
		local := openSaved(t, dir)
		data, err := local.Cover("e")
		if err != nil || shadeOf(t, data) < 115 || shadeOf(t, data) > 125 {
			t.Fatal("offline", err)
		}
		if _, err := local.Cover("a"); err != nil {
			t.Fatal("companion's cover", err)
		}
		// "a" is in the shared library, its companion is in the private one.
		if _, err := local.CoverScoped("a", "house", "shared"); err != missing {
			t.Fatal("showed the cover of a hidden companion", err)
		}
		if _, err := local.CoverScoped("e", "mine", "private"); err != nil {
			t.Fatal(err)
		}
		if _, err := local.Cover("secret"); err != missing {
			t.Fatal("never loaded", err)
		}
		asked := requests
		local.leaseUntil.Store(1)
		if _, err := local.Cover("e"); err == nil || requests != asked {
			t.Fatal("opened after the lease")
		}
	}
}

func TestBackgroundCovers(t *testing.T) {
	var asked []string
	outage := false
	dir := t.TempDir()
	c, _ := listedClient(t, dir, false, func(path, _, _, _, _ string) (*Reply, error) {
		asked = append(asked, path)
		if outage {
			return nil, offline
		}
		if path == "covers/a" {
			return &Reply{Code: 404}, nil
		}
		return ok(string(picture(900, 900, 100)))
	})
	for range 3 {
		c.RunDownloads(false, true, true)
		c.RunDownloads(true, true, false)
	}
	if len(asked) != 0 {
		t.Fatal("not idle on Wi-Fi", asked)
	}
	// An outage or one bad cover waits a minute, and doesn't hold up the rest.
	outage = true
	for range 3 {
		c.RunDownloads(true, false, true)
	}
	outage = false
	c.RunDownloads(true, false, true)
	if len(asked) != 1 {
		t.Fatal("asked again at once", asked)
	}
	c.thumbs.wait = 0
	c.RunDownloads(true, false, true)
	if !slices.Equal(asked, []string{"covers/a", "covers/e", "covers/secret"}) || len(c.thumbs.sizes) != 2 {
		t.Fatal(asked, c.thumbs.sizes)
	}
	refreshed(t, c)
	c.RunDownloads(true, false, true)
	if len(asked) != 5 || asked[3] != "covers/a" || asked[4] != "covers/e" || len(c.thumbs.sizes) != 3 {
		t.Fatal("did not start over", asked)
	}
	// A complete refresh drops what is gone, and asks again for what had none.
	next := c.shelf
	next.Items, next.byID = slices.Clone(c.shelf.Items[:2]), map[string]int{"a": 0, "e": 1}
	refreshed(t, c, &next)
	c.RunDownloads(true, false, true)
	if len(asked) != 5 || len(c.thumbs.sizes) != 2 {
		t.Fatal(asked, c.thumbs.sizes)
	}
	if files, _ := os.ReadDir(c.thumbDir()); len(files) != 2 {
		t.Fatal("kept the cover of a withdrawn book")
	}
	c.saveThumb("e", c.coverIdentity("e"), "", nil)
	refreshed(t, c)
	c.RunDownloads(true, false, true)
	if len(asked) != 6 || len(c.thumbs.sizes) != 2 {
		t.Fatal("did not ask again", asked)
	}
}

func TestCoverLimit(t *testing.T) {
	full := thumbBudget
	t.Cleanup(func() { thumbBudget = full })
	dir := t.TempDir()
	shade, calls := uint8(10), 0
	c, _ := listedClient(t, dir, false, func(string, string, string, string, string) (*Reply, error) {
		calls++
		return ok(string(picture(500, 500, shade)))
	})
	c.Cover("a")
	thumbsSaved(c)
	thumbBudget = c.thumbs.total
	for range 5 {
		c.RunDownloads(true, true, true)
	}
	c.Cover("e")
	thumbsSaved(c)
	if len(c.thumbs.sizes) != 1 || calls != 2 {
		t.Fatal("added over the limit", calls)
	}
	shade = 240
	c.Cover("a")
	thumbsSaved(c)
	if data, err := c.savedThumb("a", "", ""); err != nil || shadeOf(t, data) < 235 {
		t.Fatal("did not replace its own copy", err)
	}
}

func TestLateCoverIsNotSaved(t *testing.T) {
	for _, change := range []string{"signed out", "switched", "revoked", "removed", "replaced", "new companion"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			c, sessions := listedClient(t, dir, true, nil)
			folder, key := c.waveDir, c.coverIdentity("a")
			switch change {
			case "signed out":
				if sessions.Forget() != nil || sessions.RemoveDownloads() != nil {
					t.Fatal("sign out")
				}
			case "switched":
				d := waveClient(t, "", serveWave)
				d.login.UserID = "second"
				if err := d.EnableDownloads(dir); err != nil {
					t.Fatal(err)
				}
			case "revoked":
				c.revokeAccess()
			case "removed":
				delete(c.shelf.byID, "a")
			case "replaced":
				c.shelf.find("a").Generation = "genB"
			case "new companion":
				c.shelf.find("e").AudienceRevision++
			}
			c.saveThumb("a", key, "a", picture(9, 9, 9))
			if _, err := os.Stat(folder + "/thumbs"); !os.IsNotExist(err) {
				t.Fatal("wrote a late cover")
			}
		})
	}
}
