package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSite serves a small site with traps a crawler must handle.
func fakeSite(t *testing.T) (*httptest.Server, *atomic.Int32) {
	var privateHits atomic.Int32
	page := func(title, body string, links ...string) string {
		var b strings.Builder
		fmt.Fprintf(&b, "<html><head><title>%s</title><style>.x{color:red}</style></head><body><nav>Menu Blog</nav><p>%s</p>", title, body)
		for _, l := range links {
			fmt.Fprintf(&b, `<a href="%s">link</a>`, l)
		}
		b.WriteString("<script>var hidden = 'do not index';</script></body></html>")
		return b.String()
	}
	mux := http.NewServeMux()
	html := func(path, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != path {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, body)
		})
	}
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "User-agent: *\nDisallow: /private\n")
	})
	html("/", page("Home", "welcome home",
		"/a", "/b", "/a#section", "/private/secret", "/redirect", "/img.png",
		"mailto:me@example.com", "javascript:void(0)", "http://other.example/x"))
	html("/a", page("Page A", "alpha content", "/", "/b", "/c"))
	html("/b", `<html><head><meta name="robots" content="noindex"></head><body>secret b <a href="/d">d</a></body></html>`)
	html("/c", page("Page C", "gamma content"))
	html("/d", page("Page D", "delta content"))
	mux.HandleFunc("/private/", func(w http.ResponseWriter, r *http.Request) {
		privateHits.Add(1)
		fmt.Fprint(w, "should never be fetched")
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/c", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/img.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte{0x89, 'P', 'N', 'G'})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &privateHits
}

func crawl(t *testing.T, cfg Config) ([]Page, Stats) {
	t.Helper()
	var mu sync.Mutex
	var pages []Page
	st, err := Crawl(context.Background(), cfg, func(p Page) error {
		mu.Lock()
		defer mu.Unlock()
		pages = append(pages, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return pages, st
}

func TestCrawlSite(t *testing.T) {
	srv, privateHits := fakeSite(t)
	pages, st := crawl(t, Config{Seeds: []string{srv.URL}, MaxPages: 100, Workers: 4, SameHost: true})

	var paths []string
	for _, p := range pages {
		u, _ := url.Parse(p.URL)
		paths = append(paths, u.Path)
		if strings.Contains(p.Text, "do not index") || strings.Contains(p.Text, "color:red") || strings.Contains(p.Text, "Menu") {
			t.Errorf("%s: script/style text leaked into page text: %q", p.URL, p.Text)
		}
	}
	sort.Strings(paths)
	// "/b" is noindex (not stored) but its links are still followed, so "/d" is found.
	// "/redirect" lands on "/c", which must be stored only once.
	if want := []string{"/", "/a", "/c", "/d"}; fmt.Sprint(paths) != fmt.Sprint(want) {
		t.Errorf("stored %v, want %v", paths, want)
	}
	if privateHits.Load() != 0 {
		t.Error("robots.txt Disallow was ignored")
	}
	if st.RobotsBlocked != 1 {
		t.Errorf("RobotsBlocked = %d, want 1", st.RobotsBlocked)
	}
	if pages[0].Title != "Home" {
		t.Errorf("first page title = %q", pages[0].Title)
	}
}

func TestRedirectOffSiteIsNotStored(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Elsewhere</title>other site")
	}))
	defer other.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>Home</title>home <a href="/out">out</a>`)
	})
	mux.HandleFunc("/out", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/landing", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	pages, st := crawl(t, Config{Seeds: []string{srv.URL}, SameHost: true})
	if len(pages) != 1 || pages[0].Title != "Home" || st.Skipped != 1 {
		t.Errorf("pages=%v skipped=%d; off-site redirect target should be skipped", pages, st.Skipped)
	}
}

func TestExclude(t *testing.T) {
	srv, _ := fakeSite(t)
	pages, _ := crawl(t, Config{Seeds: []string{srv.URL}, SameHost: true, Exclude: []string{srv.URL + "/a"}})
	for _, p := range pages {
		if strings.HasPrefix(p.URL, srv.URL+"/a") {
			t.Errorf("excluded URL crawled: %s", p.URL)
		}
	}
}

func TestCrawlStopsAtMaxPages(t *testing.T) {
	srv, _ := fakeSite(t)
	pages, st := crawl(t, Config{Seeds: []string{srv.URL}, MaxPages: 2, Workers: 4, SameHost: true})
	if len(pages) != 2 || st.Stored != 2 {
		t.Errorf("stored %d pages, want 2", len(pages))
	}
}

func TestCrawlRespectsPerHostDelay(t *testing.T) {
	srv, _ := fakeSite(t)
	start := time.Now()
	crawl(t, Config{Seeds: []string{srv.URL}, MaxPages: 3, Workers: 8, SameHost: true, Delay: 50 * time.Millisecond})
	// robots.txt + 3 pages = at least 4 requests -> 3 gaps of 50ms, even with 8 workers.
	if el := time.Since(start); el < 150*time.Millisecond {
		t.Errorf("crawl took %v; politeness delay not enforced", el)
	}
}

func TestCrawlCancel(t *testing.T) {
	srv, _ := fakeSite(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Crawl(ctx, Config{Seeds: []string{srv.URL}, Delay: time.Second}, func(Page) error { return nil })
	if err == nil {
		t.Error("expected context error")
	}
}

func TestNormalizeURL(t *testing.T) {
	base, _ := url.Parse("https://Example.com/docs/intro.html")
	cases := map[string]string{
		"guide.html":                     "https://example.com/docs/guide.html",
		"/a/../b":                        "https://example.com/b",
		"#top":                           "https://example.com/docs/intro.html",
		"HTTPS://EXAMPLE.com:443/x#frag": "https://example.com/x",
		"http://example.com:80":          "http://example.com/",
		"http://example.com:8080/p?q=1":  "http://example.com:8080/p?q=1",
		"//cdn.example.com/lib.js":       "https://cdn.example.com/lib.js",
	}
	for in, want := range cases {
		if got, ok := normalizeURL(in, base); !ok || got != want {
			t.Errorf("normalizeURL(%q) = %q,%v want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"mailto:a@b.c", "javascript:alert(1)", "ftp://x/y", "http://"} {
		if got, ok := normalizeURL(bad, base); ok {
			t.Errorf("normalizeURL(%q) accepted as %q", bad, got)
		}
	}
}

func TestRobots(t *testing.T) {
	body := `
# comment
User-agent: badbot
Disallow: /

User-agent: *
Disallow: /admin
Disallow: /*.pdf$
Allow: /admin/public

User-agent: goseek-bot
Disallow: /no-goseek
`
	star := parseRobots(body, "otherbot/1.0")
	ours := parseRobots(body, "goseek-bot/0.1")
	checks := []struct {
		r    *robotsRules
		path string
		want bool
	}{
		{star, "/", true},
		{star, "/admin/users", false},
		{star, "/admin/public/page", true}, // longer Allow beats shorter Disallow
		{star, "/files/report.pdf", false},
		{star, "/files/report.pdf?x=1", true}, // $ anchors to the end
		{ours, "/admin/users", true},          // our own group replaces "*"
		{ours, "/no-goseek/x", false},
		{parseRobots("", "x"), "/anything", true},
		{parseRobots("User-agent: *\nDisallow:\n", "x"), "/anything", true},
	}
	for _, c := range checks {
		if got := c.r.allowed(c.path); got != c.want {
			t.Errorf("allowed(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}
