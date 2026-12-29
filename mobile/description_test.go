package mobile

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDescriptionText(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"<P><I>Bracken </I>is the first <b>book</b>!</P>", "Bracken is the first book!"},
		{"<p>June&nbsp;&amp; Mae.</p><p>Here<br/>there</p>", "June & Mae.\n\nHere\nthere"},
		{"<ul><li>One</li><li>Deux &#x2014; 二</li></ul>", "One\nDeux — 二"},
		{"<p> </p>  <!--quiet--><style>body{}</style><img src='remote'>", ""},
		{"<head><title>Metadata</title></head><body>A <a href='x>y'>link</a>.</body>", "A link."},
		{"<P>A<script>hidden()</script> &lt; B<template>noise</template></P>", "A < B"},
		{"<p>First<STYLE>hidden", "First"},
		{"<p>First<SCRIPT>hidden", "First"},
		{"<title>After the storm<p>Low tide", "After the storm\n\nLow tide"},
		{"<textarea>After the storm<p>Low tide", "After the storm\n\nLow tide"},
		{"&lt;P&gt;Tea &amp; coffee&lt;/P&gt;", "Tea & coffee"},
		{"&lt;I&gt;Sea&lt;/I&gt; glass", "Sea glass"},
		{"AT&amp;amp;T / &amp;lt;", "AT&amp;T / &lt;"},
		{"<p>AT&amp;amp;T &#60; 5</p>", "AT&amp;T < 5"},
		{"1 < 2 &amp; 4 > 3\n\nEnd", "1 < 2 & 4 > 3\n\nEnd"},
		{"Dear <Name>, x <y", "Dear <Name>, x <y"},
		{"<P>Dear <Name>, x <y", "Dear <Name>, x <y"},
		{"<p>line one\n  continues <em>here</em>.</p>", "line one continues here."},
		{"<p><br>&nbsp;</p>", ""},
		{"<table><tbody><tr><td>One</td><td>Two</td></tr></tbody></table>", "One Two"},
		{"<details><summary>More</summary>The tide turns</details>", "More\nThe tide turns"},
		{"<i>North</i>\n  \nSouth", "North\n\nSouth"},
		{"<head><title>Meta</title><p>Chapter", "Chapter"},
		{"<svg><p>First", "First"},
		{"<p>First</p", "First"},
		{"First<a", "First"},
		{"<i>First</i><span class", "First"},
		{`Read more<a href="`, "Read more"},
	} {
		if got := DescriptionText(tc.raw); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.raw, got, tc.want)
		}
	}
	if got := DescriptionText(strings.Repeat("海", 100000)); len(got) > 256<<10 || !utf8.ValidString(got) {
		t.Fatal("invalid bounded text")
	}
}
