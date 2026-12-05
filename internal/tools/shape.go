package tools

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// Results are reshaped for the model after the cache: the cache keeps the
// CLI's full object, and each call trims its own copy.

const (
	// defaultEmailPage is the page size when list_emails or search_emails
	// names none.
	defaultEmailPage = 10
	// defaultMaxChars is how much body read_email returns when the call
	// names no maxChars.
	defaultMaxChars = 20000
)

// compactEnvelopes rewrites each envelope as id, date, subject, from (or to
// for a recipient listing) as "Name <address>" strings, flags as names, and
// hasAttachment when the listing asked for it.
func compactEnvelopes(obj map[string]any, recipient bool) map[string]any {
	rows, ok := obj["envelopes"].([]any)
	if !ok {
		return obj
	}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		env, ok := row.(map[string]any)
		if !ok {
			out = append(out, row)
			continue
		}
		slim := map[string]any{
			"id":      env["id"],
			"date":    env["date"],
			"subject": env["subject"],
			"flags":   flagNames(env["flags"]),
		}
		if recipient {
			slim["to"] = addressList(env["to"])
		} else {
			slim["from"] = addressList(env["from"])
		}
		if has, ok := env["hasAttachment"].(bool); ok {
			slim["hasAttachment"] = has
		}
		out = append(out, slim)
	}
	obj["envelopes"] = out
	return obj
}

func flagNames(raw any) []string {
	items, _ := raw.([]any)
	names := make([]string, 0, len(items))
	for _, item := range items {
		switch flag := item.(type) {
		case string:
			names = append(names, flag)
		case map[string]any:
			if name, ok := flag["iana"].(string); ok && name != "" {
				names = append(names, name)
			} else if name, ok := flag["raw"].(string); ok && name != "" {
				names = append(names, name)
			}
		}
	}
	return names
}

func addressList(raw any) []string {
	items, _ := raw.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		addr, ok := item.(map[string]any)
		if !ok {
			continue
		}
		email, _ := addr["email"].(string)
		name, _ := addr["name"].(string)
		switch {
		case name != "" && email != "":
			out = append(out, name+" <"+email+">")
		case email != "":
			out = append(out, email)
		case name != "":
			out = append(out, name)
		}
	}
	return out
}

// trimMessage keeps one body. html is dropped unless includeHTML is set;
// an email with no text part gets text converted from its html, marked
// textFromHtml. Each body longer than maxChars is cut there and the result
// is marked truncated with the full length in textLength. maxChars zero
// keeps the whole body.
func trimMessage(msg map[string]any, includeHTML bool, maxChars int) map[string]any {
	text, _ := msg["text"].(string)
	htmlBody, _ := msg["html"].(string)
	if strings.TrimSpace(text) == "" && strings.TrimSpace(htmlBody) != "" {
		text = htmlToText(htmlBody)
		msg["text"] = text
		msg["textFromHtml"] = true
	}
	if !includeHTML {
		delete(msg, "html")
	}
	if cut, total, ok := cutRunes(text, maxChars); ok {
		msg["text"] = cut
		msg["truncated"] = true
		msg["textLength"] = total
	}
	if includeHTML {
		if cut, total, ok := cutRunes(htmlBody, maxChars); ok {
			msg["html"] = cut
			msg["truncated"] = true
			msg["htmlLength"] = total
		}
	}
	return msg
}

func cutRunes(s string, max int) (string, int, bool) {
	if max <= 0 || len(s) <= max {
		return s, 0, false
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s, 0, false
	}
	return string(runes[:max]), len(runes), true
}

var (
	spaceRun   = regexp.MustCompile(`[ \t\f\v\x{00a0}\x{200b}\x{200c}\x{200d}\x{feff}]+`)
	newlineRun = regexp.MustCompile(`\n{3,}`)
)

// htmlToText turns an HTML body into readable text: scripts, styles, and
// the head are dropped, blocks become lines, list items get a dash, and an
// http(s) link keeps its address after its text.
func htmlToText(src string) string {
	z := html.NewTokenizer(strings.NewReader(src))
	var b strings.Builder
	skip := 0
	// hrefs and starts track open links: the address and where the link's
	// text began. The address is added after the text unless the text
	// already is that address.
	var hrefs []string
	var starts []int
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return tidyText(b.String())
		case html.TextToken:
			if skip == 0 {
				b.WriteString(string(z.Text()))
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			switch tag {
			case "script", "style", "head", "title", "noscript", "template":
				if tt == html.StartTagToken {
					skip++
				}
				continue
			case "br", "hr":
				b.WriteString("\n")
			case "li":
				b.WriteString("\n- ")
			case "td", "th":
				b.WriteString(" ")
			case "img":
				if alt := attr(z, hasAttr, "alt"); strings.TrimSpace(alt) != "" && skip == 0 {
					b.WriteString(alt)
				}
				continue
			case "a":
				href := attr(z, hasAttr, "href")
				if !strings.HasPrefix(href, "http://") && !strings.HasPrefix(href, "https://") {
					href = ""
				}
				hrefs = append(hrefs, href)
				starts = append(starts, b.Len())
				continue
			}
			if blockTag(tag) {
				b.WriteString("\n")
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			tag := string(name)
			switch tag {
			case "script", "style", "head", "title", "noscript", "template":
				if skip > 0 {
					skip--
				}
				continue
			case "a":
				if n := len(hrefs); n > 0 {
					href, start := hrefs[n-1], starts[n-1]
					label := strings.TrimSpace(b.String()[start:])
					if href != "" && skip == 0 && label != href && strings.TrimSuffix(label, "/") != strings.TrimSuffix(href, "/") {
						b.WriteString(" (" + href + ")")
					}
					hrefs, starts = hrefs[:n-1], starts[:n-1]
				}
				continue
			}
			if blockTag(tag) {
				b.WriteString("\n")
			}
		}
	}
}

func attr(z *html.Tokenizer, more bool, want string) string {
	for more {
		var key, val []byte
		key, val, more = z.TagAttr()
		if string(key) == want {
			return string(val)
		}
	}
	return ""
}

func blockTag(tag string) bool {
	switch tag {
	case "p", "div", "tr", "table", "ul", "ol", "section", "article", "header", "footer",
		"blockquote", "pre", "h1", "h2", "h3", "h4", "h5", "h6", "main", "nav", "aside", "center":
		return true
	}
	return false
}

func tidyText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(spaceRun.ReplaceAllString(line, " "))
	}
	s = strings.Join(lines, "\n")
	s = newlineRun.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
