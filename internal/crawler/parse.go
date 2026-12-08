package crawler

import (
	"io"
	"net"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// parsed is what we extract from one HTML page.
type parsed struct {
	title    string
	text     string
	links    []string
	noindex  bool // <meta name="robots" content="noindex">
	nofollow bool // <meta name="robots" content="nofollow">
}

// skipText lists elements whose content is not visible page text.
var skipText = map[string]bool{
	"script": true, "style": true, "noscript": true, "svg": true,
	"template": true, "iframe": true, "head": true,
	// Site chrome repeated on every page: indexing it would make every page
	// match words like "Blog" or "Documentation" and pollute snippets.
	"nav": true, "footer": true,
}

// parseHTML builds the DOM tree and walks it once (depth-first), collecting
// the title, visible text and outgoing links resolved against base.
func parseHTML(r io.Reader, base *url.URL) (*parsed, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}
	p := &parsed{}
	var text strings.Builder
	seen := map[string]bool{}

	var walk func(n *html.Node, hidden bool)
	walk = func(n *html.Node, hidden bool) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "title":
				if p.title == "" && n.FirstChild != nil {
					p.title = collapse(n.FirstChild.Data)
				}
			case "meta":
				if strings.EqualFold(attr(n, "name"), "robots") {
					c := strings.ToLower(attr(n, "content"))
					p.noindex = p.noindex || strings.Contains(c, "noindex") || strings.Contains(c, "none")
					p.nofollow = p.nofollow || strings.Contains(c, "nofollow") || strings.Contains(c, "none")
				}
			case "a":
				if href := attr(n, "href"); href != "" && !strings.Contains(attr(n, "rel"), "nofollow") {
					if u, ok := normalizeURL(href, base); ok && !seen[u] {
						seen[u] = true
						p.links = append(p.links, u)
					}
				}
			}
			hidden = hidden || skipText[n.Data]
		}
		if n.Type == html.TextNode && !hidden {
			text.WriteString(n.Data)
			text.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, hidden)
		}
	}
	walk(doc, false)

	p.text = collapse(text.String())
	if p.nofollow {
		p.links = nil
	}
	return p, nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// collapse squeezes all runs of whitespace into single spaces.
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// normalizeURL resolves raw against base and canonicalises it, so that
// "HTTP://Example.com:80/a#top" and "http://example.com/a" count as ONE URL.
// Without this the crawler would fetch the same page many times.
func normalizeURL(raw string, base *url.URL) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false // mailto:, javascript:, ftp:, ...
	}
	u.Fragment = ""
	u.RawFragment = ""
	u.User = nil
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if host == "" {
		return "", false
	}
	u.Host = host
	if strings.Contains(host, ":") { // IPv6 literal needs brackets
		u.Host = "[" + host + "]"
	}
	if port != "" {
		u.Host = net.JoinHostPort(host, port)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), true
}
