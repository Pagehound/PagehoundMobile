package mobile

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"golang.org/x/text/unicode/norm"
	"html"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
)

var badBook = errors.New("Couldn’t read this section. Try another section or refresh the book.")

// zip.Reader reads the central directory and selected entries on demand.
// The current window is discarded when the section request completes.
type remoteZIP struct {
	c      *Client
	b      edition
	start  int64
	block  []byte
	budget int64
}

func (z *remoteZIP) ReadAt(p []byte, off int64) (n int, err error) {
	for len(p) > 0 {
		if off < 0 || off >= z.b.Tracks[0].Bytes {
			return n, io.EOF
		}
		if off < z.start || off >= z.start+int64(len(z.block)) {
			if z.budget <= 0 {
				return n, badBook
			}
			z.block, err = z.c.window(z.b, 0, off, 64<<10)
			if err != nil {
				return n, err
			}
			z.budget -= int64(len(z.block))
			z.start = off
		}
		k := copy(p, z.block[off-z.start:])
		off += int64(k)
		n += k
		p = p[k:]
	}
	return n, nil
}
func entry(z *zip.Reader, name string, limit int64) ([]byte, error) {
	if name == "" || strings.ContainsAny(name, "\\:") || path.Clean(name) != name || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "../") {
		return nil, badBook
	}
	for _, f := range z.File {
		if f.Name != name {
			continue
		}
		if f.UncompressedSize64 > uint64(limit) {
			return nil, badBook
		}
		r, err := f.Open()
		if err != nil {
			return nil, badBook
		}
		defer r.Close()
		data, err := io.ReadAll(io.LimitReader(r, limit+1))
		if err != nil || int64(len(data)) > limit {
			return nil, badBook
		}
		return data, nil
	}
	return nil, badBook
}
func readingOrder(z *zip.Reader, toc map[string]string) ([]string, error) {
	if len(z.File) > 50000 {
		return nil, badBook
	}
	file, err := entry(z, "META-INF/container.xml", 128<<10)
	if err != nil {
		return nil, err
	}
	var container struct {
		Files []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if xml.Unmarshal(file, &container) != nil || len(container.Files) == 0 {
		return nil, badBook
	}
	opf := container.Files[0].Path
	file, err = entry(z, opf, 2<<20)
	if err != nil {
		return nil, err
	}
	var pkg struct {
		Items []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			Properties string `xml:"properties,attr"`
			Type       string `xml:"media-type,attr"`
		} `xml:"manifest>item"`
		Spine []struct {
			Refs []struct {
				ID     string `xml:"idref,attr"`
				Linear string `xml:"linear,attr"`
			} `xml:"itemref"`
		} `xml:"spine"`
	}
	if xml.Unmarshal(file, &pkg) != nil || len(pkg.Spine) != 1 || len(pkg.Spine[0].Refs) > 4096 {
		return nil, badBook
	}
	files := make(map[string]string)
	for _, i := range pkg.Items {
		href, err := url.PathUnescape(strings.SplitN(i.Href, "#", 2)[0])
		if err != nil || strings.HasPrefix(href, "/") || strings.ContainsAny(href, "\\:") {
			continue
		}
		files[i.ID] = path.Join(path.Dir(opf), href)
		if len(toc) == 0 && (strings.Contains(" "+i.Properties+" ", " nav ") || i.Type == "application/x-dtbncx+xml") {
			if data, err := entry(z, files[i.ID], 512<<10); err == nil {
				navigation(data, files[i.ID], toc)
			}
		}
	}
	var order []string
	for _, r := range pkg.Spine[0].Refs {
		if r.Linear != "no" {
			order = append(order, files[r.ID])
		}
	}
	return order, nil
}

var entities = regexp.MustCompile(`&[a-zA-Z0-9]{1,31};`)

func paragraphs(src []byte) ([]string, error) {
	src = entities.ReplaceAllFunc(src, func(x []byte) []byte {
		switch string(x) {
		case "&amp;", "&quot;", "&apos;", "&lt;", "&gt;":
			return x
		}
		var s bytes.Buffer
		xml.EscapeText(&s, []byte(html.UnescapeString(string(x))))
		return s.Bytes()
	})
	dec := xml.NewDecoder(bytes.NewReader(src))
	var out []string
	var text strings.Builder
	flush := func() {
		if line := strings.Join(strings.Fields(text.String()), " "); line != "" {
			out = append(out, line)
		}
		text.Reset()
	}
	block := func(tag string) bool {
		switch tag {
		case "p", "div", "br", "li", "section", "h1", "h2", "h3", "h4", "h5", "blockquote", "tr", "hr":
			return true
		}
		return false
	}
	depth, body, skip := 0, 0, 0
	for n := 0; n < 125000; n++ {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, badBook
		}
		switch t := tok.(type) {
		case xml.Directive:
			if bytes.ContainsRune(t, '[') {
				return nil, badBook
			}
		case xml.StartElement:
			depth++
			if depth > 80 {
				return nil, badBook
			}
			if t.Name.Local == "body" && body == 0 {
				body = depth
			}
			if body == 0 || skip > 0 {
				continue
			}
			switch t.Name.Local {
			case "script", "style", "svg", "math", "template", "iframe", "object", "form", "audio", "video", "noscript":
				skip = depth
			}
			for _, a := range t.Attr {
				if a.Name.Local == "hidden" {
					skip = depth
				}
			}
			if skip == 0 && block(t.Name.Local) {
				flush()
			}
		case xml.CharData:
			if body > 0 && skip == 0 {
				text.Write(t)
			}
		case xml.EndElement:
			if body > 0 && skip == 0 && block(t.Name.Local) {
				flush()
			}
			if depth == skip {
				skip = 0
			}
			if depth == body {
				flush()
				return out, nil
			}
			depth--
		}
	}
	return nil, badBook
}

// Version 1 integrity check only. No audio data, timing inference or local matching.
func fingerprint(rows []string) section {
	raw := strings.Map(func(r rune) rune {
		if r == '’' {
			return '\''
		}
		if r > 0xffff {
			return ' '
		}
		return r
	}, strings.Join(rows, " "))
	s := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKD.String(raw))
	var buf strings.Builder
	count := 0
	word, quote := false, false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		digit := ch >= '0' && ch <= '9'
		if digit && quote {
			word = false
			quote = false
		}
		if ch >= 'a' && ch <= 'z' || digit {
			if !word {
				if count > 0 {
					buf.WriteByte(' ')
				}
				count++
			}
			word = true
			buf.WriteByte(ch)
		} else if ch == '\'' && word && !quote && i+1 < len(s) && s[i+1] >= 'a' && s[i+1] <= 'z' {
			quote = true
			buf.WriteByte(ch)
		} else {
			word = false
			quote = false
		}
	}
	return section{count, fmt.Sprintf("%x", sha256.Sum256([]byte(buf.String())))}
}

func (c *Client) Section(id string, index int) (string, error) {
	b, ok := c.item(id)
	c.mu.RLock()
	allowed := c.shelf.Download
	c.mu.RUnlock()
	if !ok || b.Kind != "epub" || !allowed {
		return "", denied
	}
	if c.local && !b.Stored {
		return "", connectFirst
	}
	z, err := zip.NewReader(&remoteZIP{c: c, b: b, budget: 12 << 20}, b.Tracks[0].Bytes)
	if err != nil {
		return "", badBook
	}
	toc := map[string]string{}
	order, err := readingOrder(z, toc)
	if err != nil || index < 0 || index >= len(order) {
		return "", badBook
	}
	data, err := entry(z, order[index], 2<<20)
	if err != nil {
		return "", err
	}
	rows, err := paragraphs(data)
	if err != nil {
		return "", err
	}
	if rows == nil {
		rows = []string{}
	}
	ready := false
	if b.MapID != "" {
		if mate, ok := c.item(b.Pair); ok && c.prepare(b, mate) == nil {
			ready = c.verify(b, index, len(order), rows)
		}
	}
	if c.Closed() {
		return "", expired
	}
	titles := make([]string, len(order))
	for i, name := range order {
		titles[i] = toc[name]
	}
	return encode(struct {
		Titles    []string
		Publisher string
		Rows      []string
		Count     int
		Ready     bool
	}{titles, publisherFace(data), rows, len(order), ready}), nil
}
