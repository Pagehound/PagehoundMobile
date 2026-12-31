package mobile

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Small covers for the saved library, in the account's folder. Unlike the
// artwork cache they cover every listed book, for streaming accounts too.
const (
	thumbWidth, thumbHeight = 480, 720
	thumbPixels             = 24 << 20 // larger sources are left out
	thumbPending            = 16
)

// About 5,000 books. Never evict one listed book for another, or the
// background work would fetch covers forever.
var thumbBudget int64 = 250 << 20

// Guarded by disk, except for pending.
type thumbs struct {
	sizes   map[string]int64 // what is in the folder, or nil until read
	total   int64
	none    map[string]bool // no usable cover, remembered for this session
	next    int             // where the background work goes on
	wait    int64           // after a failure, when it goes on
	pending atomic.Int64
}

// One decode at a time. A large cover takes a lot of memory.
var thumbWork sync.Mutex

func coverKey(scope string, b, mate *edition) string {
	var gen string
	var rev int64
	if mate != nil {
		gen, rev = mate.Generation, mate.AudienceRevision
	}
	return pictureKey(scope, b, b.Pair, gen, rev)
}

func coverKeys(lib *library, scope string) map[string]bool {
	keys := make(map[string]bool, len(lib.Items))
	for i := range lib.Items {
		b := &lib.Items[i]
		keys[coverKey(scope, b, lib.find(b.Pair))] = true
	}
	return keys
}

func (c *Client) thumbDir() string { return filepath.Join(c.waveDir, "thumbs") }

// Call with c.mu and disk held.
func (c *Client) thumbKey(id string) string {
	b := c.listed(id)
	if b == nil || !c.ownsWaves() || c.listScope == "" {
		return ""
	}
	return coverKey(c.listScope, b, c.shelf.find(b.Pair))
}

// Which edition the picture came from, and what the server sent.
func thumbSource(from string, data []byte) string {
	return fmt.Sprintf("%s %x\n", from, sha256.Sum256(data))
}

// Needs disk held.
func (c *Client) scanThumbs() {
	if c.thumbs.sizes != nil {
		return
	}
	c.thumbs.sizes, c.thumbs.total = map[string]int64{}, 0
	files, _ := os.ReadDir(c.thumbDir())
	for _, f := range files {
		if st, err := f.Info(); err == nil && hexDigest.MatchString(f.Name()) {
			c.thumbs.sizes[f.Name()] = st.Size()
			c.thumbs.total += st.Size()
		}
	}
}
func (c *Client) removeThumb(key string) {
	c.scanThumbs()
	if size, ok := c.thumbs.sizes[key]; ok && os.Remove(filepath.Join(c.thumbDir(), key)) == nil {
		delete(c.thumbs.sizes, key)
		c.thumbs.total -= size
	}
}
func (c *Client) roomForThumb(key string, size int64) bool {
	old, exists := c.thumbs.sizes[key]
	return hasRoom(filepath.Dir(c.waveDir), size) && (exists || c.thumbs.total-old+size <= thumbBudget)
}

// A picture that came from the companion isn't shown where the companion
// isn't part of the view.
func (c *Client) savedThumb(id, branch, scope string) ([]byte, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	key := c.thumbKey(id)
	if key == "" {
		return nil, missing
	}
	data, err := os.ReadFile(filepath.Join(c.thumbDir(), key))
	head, picture, found := bytes.Cut(data, []byte("\n"))
	from, _, _ := strings.Cut(string(head), " ")
	if err != nil || !found || len(picture) == 0 {
		return nil, missing
	}
	if from != id {
		if mate := c.shelf.find(from); mate == nil || !mate.inScope(branch, scope) {
			return nil, missing
		}
	}
	return picture, nil
}

// What this device has without a connection.
func (c *Client) keptCover(id, branch, scope string) ([]byte, error) {
	if data, err := c.savedCover(id); err == nil {
		return data, nil
	}
	return c.savedThumb(id, branch, scope)
}

// Taken before a request, so a late answer can't become the cover of an
// edition that replaced this one under the same ID.
func (c *Client) coverIdentity(id string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	return c.thumbKey(id)
}

// Keep a small copy of a cover the server just sent. Nil means that it has
// none. The view doesn't wait for this.
func (c *Client) keepThumb(id, key, from string, data []byte) {
	if c.thumbs.pending.Add(1) > thumbPending {
		c.thumbs.pending.Add(-1)
		return // the background work gets it later
	}
	go func() {
		defer c.thumbs.pending.Add(-1)
		c.saveThumb(id, key, from, data)
	}()
}

func (c *Client) saveThumb(id, key, from string, data []byte) {
	thumbWork.Lock()
	defer thumbWork.Unlock()
	source := thumbSource(from, data)
	wanted := c.withThumb(id, key, func(name string) bool {
		if data == nil {
			c.removeThumb(name)
			c.noThumb(name)
			return false
		}
		if c.thumbs.sizes[name] > 0 {
			if f, err := os.Open(filepath.Join(c.thumbDir(), name)); err == nil {
				head := make([]byte, len(source))
				_, err = io.ReadFull(f, head)
				f.Close()
				if err == nil && string(head) == source {
					return false
				}
			}
		}
		return c.roomForThumb(name, 0)
	})
	if !wanted {
		return
	}
	small := shrink(data)
	c.withThumb(id, key, func(name string) bool {
		if small == nil {
			// Never show an old cover for a new one that can't be read.
			c.removeThumb(name)
			c.noThumb(name)
			return false
		}
		out := append([]byte(source), small...)
		size := int64(len(out))
		if !c.roomForThumb(name, size) {
			return false
		}
		_ = os.Mkdir(c.waveDir, 0700)
		_ = os.Mkdir(c.thumbDir(), 0700)
		tmp := filepath.Join(c.thumbDir(), "new")
		if os.WriteFile(tmp, out, 0600) != nil || os.Rename(tmp, filepath.Join(c.thumbDir(), name)) != nil {
			os.Remove(tmp)
			return false
		}
		c.thumbs.total += size - c.thumbs.sizes[name]
		c.thumbs.sizes[name] = size
		delete(c.thumbs.none, name)
		return true
	})
}

// Run with the locks held if the book is still the same one.
func (c *Client) withThumb(id, key string, use func(key string) bool) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	if key == "" || c.local || key != c.thumbKey(id) {
		return false
	}
	c.scanThumbs()
	return use(key)
}
func (c *Client) noThumb(key string) {
	if c.thumbs.none == nil {
		c.thumbs.none = map[string]bool{}
	}
	c.thumbs.none[key] = true
}

// Fit the picture and drop everything but its pixels. Nil if it can't be read.
func shrink(data []byte) []byte {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width < 1 || size.Height < 1 || int64(size.Width)*int64(size.Height) > thumbPixels {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	scale := min(1, thumbWidth/float64(w), thumbHeight/float64(h))
	fit := image.Rect(0, 0, max(1, int(float64(w)*scale+.5)), max(1, int(float64(h)*scale+.5)))
	if w > 4*fit.Dx() {
		// A smooth reduction of a very large source needs too much memory.
		half := image.NewRGBA(image.Rect(0, 0, 2*fit.Dx(), 2*fit.Dy()))
		draw.ApproxBiLinear.Scale(half, half.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = half
	}
	out := image.NewRGBA(fit)
	draw.Draw(out, fit, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.BiLinear.Scale(out, fit, src, src.Bounds(), draw.Over, nil)
	var small bytes.Buffer
	if jpeg.Encode(&small, out, &jpeg.Options{Quality: 82}) != nil {
		return nil
	}
	return small.Bytes()
}

// Call with a complete catalog and disk held.
func (c *Client) reconcileThumbs(keep map[string]bool) {
	if !c.ownsWaves() {
		return
	}
	c.thumbs.next, c.thumbs.wait, c.thumbs.none = 0, 0, nil
	c.scanThumbs()
	os.Remove(filepath.Join(c.thumbDir(), "new"))
	for name := range c.thumbs.sizes {
		if !keep[name] {
			c.removeThumb(name)
		}
	}
}

// Called by the download worker on unmetered Wi-Fi while nothing plays.
func (c *Client) fetchMissingThumbs() {
	deadline := time.Now().Add(2 * time.Second)
	for n := 0; n < 4 && time.Now().Before(deadline); n++ {
		id := c.missingThumb()
		if id == "" || c.stale.Load() {
			return
		}
		b, _ := c.item(id)
		key, mate := c.coverIdentity(id), c.coverIdentity(b.Pair)
		from, data, err := c.fetchCover(id, "", "")
		disk.Lock()
		c.thumbs.next++
		if err != nil && err != missing && err != invalid {
			// One bad cover must not hold up the rest, nor an outage ask
			// again and again. The next complete refresh starts over.
			c.thumbs.wait = time.Now().Unix() + 60
			disk.Unlock()
			return
		}
		disk.Unlock()
		c.saveThumb(id, key, from, data)
		if b.Kind == "audio" && (from == b.Pair || from == "") && err != invalid {
			// That was the ebook's cover, so the ebook needs no request.
			c.saveThumb(b.Pair, mate, from, data)
		}
	}
}

func (c *Client) missingThumb() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	disk.Lock()
	defer disk.Unlock()
	if !c.ownsWaves() || c.Closed() || c.AccessChanged() || time.Now().Unix() < c.thumbs.wait {
		return ""
	}
	c.scanThumbs()
	for ; c.thumbs.next < len(c.shelf.Items); c.thumbs.next++ {
		id := c.shelf.Items[c.thumbs.next].ID
		key := c.thumbKey(id)
		if key == "" || c.thumbs.sizes[key] > 0 || c.thumbs.none[key] {
			continue
		}
		if !c.roomForThumb(key, 256<<10) {
			return ""
		}
		return id
	}
	return ""
}
