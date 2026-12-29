package mobile

import (
	"html"
	"strings"
	"unicode"

	xhtml "golang.org/x/net/html"
)

// DescriptionText returns text for native labels only. Keep the source field
// untouched for metadata editing, synchronization and offline snapshots.
func DescriptionText(source string) string {
	// Book descriptions are limited to 64,000 bytes. Author profiles may
	// occupy a larger response. Bound work even for an older server.
	const limit = 256 << 10
	if len(source) > limit {
		source = strings.ToValidUTF8(source[:limit], "")
	}
	if strings.Contains(source, "<") {
		if text, markup, _ := descriptionFragment(source, false); markup {
			return text
		}
	}
	plain := html.UnescapeString(source)
	// Some providers escape an entire fragment. Only reinterpret a block
	// or a matching inline pair, and never decode its entities a second time.
	if plain != source && strings.Contains(plain, "<") {
		if text, _, structural := descriptionFragment(plain, true); structural {
			return text
		}
	}
	return strings.TrimSpace(plain)
}

func descriptionFragment(source string, decoded bool) (text string, markup, structural bool) {
	z := xhtml.NewTokenizer(strings.NewReader(source))
	var out strings.Builder
	var hidden string
	var space bool
	breaks := 0
	open := make(map[string]bool)
	hasTitleEnd := strings.Contains(strings.ToLower(source), "</title")
	write := func(s string) {
		for _, r := range s {
			if unicode.IsSpace(r) {
				space = true
				continue
			}
			if out.Len() > 0 {
				if breaks > 0 {
					out.WriteString("\n\n"[:breaks])
				} else if space {
					out.WriteByte(' ')
				}
			}
			breaks, space = 0, false
			out.WriteRune(r)
		}
	}
	for {
		token := z.Next()
		switch token {
		case xhtml.ErrorToken:
			// Keep a trailing, incomplete comparison such as "x <y".
			if hidden == "" && len(z.Raw()) > 0 {
				write(string(z.Raw()))
			}
			return out.String(), markup, structural
		case xhtml.CommentToken, xhtml.DoctypeToken:
			markup = true
		case xhtml.TextToken:
			if hidden != "" {
				continue
			}
			if decoded {
				write(string(z.Raw()))
			} else {
				write(string(z.Text()))
			}
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken, xhtml.EndTagToken:
			raw := string(z.Raw())
			key, attrs := z.TagName()
			name := string(key)
			end := token == xhtml.EndTagToken
			if name != "script" && name != "style" {
				z.NextIsNotRawText()
			}
			if hidden != "" {
				if (end && name == hidden) || (hidden == "head" && name == "body") {
					hidden = ""
				}
				continue
			}
			switch name {
			case "script", "style", "head", "template", "noscript", "svg", "iframe", "title":
				if token == xhtml.StartTagToken && (name != "title" || hasTitleEnd) {
					hidden = name
				}
				structural = true
			case "p", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6", "section", "article", "hr":
				structural, breaks = true, 2
			case "br":
				structural, breaks = true, min(2, breaks+1)
			case "li", "ul", "ol", "div", "pre", "tr", "table", "figure", "figcaption", "dl", "dt", "dd", "address", "header", "footer", "main", "aside":
				structural, breaks = true, max(1, breaks)
			case "td", "th":
				space = true
			case "html", "body", "img", "input", "link", "meta", "source", "wbr", "base":
				structural = true
			case "a", "abbr", "b", "i", "em", "strong", "small", "s", "u", "span", "q", "cite", "code", "sub", "sup", "del", "ins", "strike", "font", "mark", "big", "center", "tt", "bdi", "bdo", "time", "label", "textarea":
				if end && open[name] {
					structural = true
				}
				open[name] = !end
			default:
				// Placeholders such as <Name> can be part of ordinary prose.
				if !attrs {
					write(raw)
				}
				continue
			}
			markup = true
		}
	}
}
