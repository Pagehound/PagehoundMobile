package mobile

import (
	"bytes"
	"encoding/xml"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Only resolve links against known linear spine entries. Never fetch URLs
// supplied by a book or retain the navigation document after rendering.
func navigation(data []byte, src string, out map[string]string) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	label, href := "", ""
	capture := false
	save := func() {
		name, e := url.PathUnescape(strings.SplitN(href, "#", 2)[0])
		if e != nil || name == "" || strings.ContainsAny(name, "\\:") {
			return
		}
		name = path.Join(path.Dir(src), name)
		if out[name] == "" {
			out[name] = strings.Join(strings.Fields(label), " ")
		}
	}
	for {
		t, err := dec.Token()
		if err != nil {
			return
		}
		switch x := t.(type) {
		case xml.StartElement:
			if x.Name.Local == "a" || x.Name.Local == "text" {
				label = ""
				href = ""
				capture = true
			}
			for _, a := range x.Attr {
				if x.Name.Local == "a" && a.Name.Local == "href" {
					href = a.Value
				}
				if x.Name.Local == "content" && a.Name.Local == "src" {
					href = a.Value
					save()
				}
			}
		case xml.CharData:
			if capture && len(label) < 400 {
				label += string(x)
			}
		case xml.EndElement:
			if x.Name.Local == "a" {
				save()
			}
			if x.Name.Local == "a" || x.Name.Local == "text" {
				capture = false
			}
		}
	}
}

var facePattern = regexp.MustCompile(`(?i)font-family\s*:\s*['"]?([a-z][a-z0-9 _-]{0,70})`)

func publisherFace(data []byte) string {
	if m := facePattern.FindSubmatch(data); len(m) > 1 {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}
