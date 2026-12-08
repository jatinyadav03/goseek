// Package crawler is a polite, concurrent web crawler.
//
// Architecture (one coordinator, N workers):
//
//	          jobs chan                    results chan
//	frontier ──────────► worker 1..N ──────────────────► coordinator
//	   ▲                 (robots, rate                       │
//	   │                  limit, fetch,                      │ dedupe links
//	   └──────────────────  parse)                           │ via Bloom filter
//	                 new URLs  ◄─────────────────────────────┘
//
// Only the coordinator goroutine touches the frontier queue and the Bloom
// filter, so they need no locks. Workers share just the robots.txt cache and
// the per-host rate limiter, which have their own mutexes.
package crawler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"goseek/internal/bloom"
)

// Config controls a crawl.
type Config struct {
	Seeds        []string
	MaxPages     int           // stop after this many pages are stored
	Workers      int           // concurrent fetchers
	Delay        time.Duration // minimum gap between requests to the same host
	SameHost     bool          // only follow links to the seeds' hosts
	Include      []string      // if set, only follow URLs with one of these prefixes
	Exclude      []string      // never follow URLs with one of these prefixes
	UserAgent    string
	Timeout      time.Duration // per request
	MaxBodyBytes int64
	Client       *http.Client // optional, for tests
}

// Page is one crawled document; it is what we write to disk.
type Page struct {
	URL   string   `json:"url"`
	Title string   `json:"title"`
	Text  string   `json:"text"`
	Links []string `json:"links"`
}

// Stats summarises a crawl.
type Stats struct {
	Stored        int // pages handed to emit
	Failed        int // network / HTTP / parse errors
	RobotsBlocked int // skipped because robots.txt disallows them
	Skipped       int // not HTML, noindex, or duplicate after redirect
	Discovered    int // unique URLs added to the frontier
	BloomBytes    int
}

type result struct {
	url    string
	page   *Page
	err    error
	robots bool     // blocked by robots.txt
	skip   bool     // fetched fine but not indexable
	links  []string // links to follow even when the page itself is skipped (noindex)
}

// Crawl runs until MaxPages pages are stored, the frontier is empty, or ctx
// is cancelled. emit is called from a single goroutine, in crawl order.
func Crawl(ctx context.Context, cfg Config, emit func(Page) error) (Stats, error) {
	cfg = withDefaults(cfg)
	var st Stats

	hosts := map[string]bool{}
	seen := bloom.New(max(cfg.MaxPages*50, 10_000), 0.01) // pages link to many more URLs than we fetch
	st.BloomBytes = seen.SizeBytes()
	var queue []string
	for _, s := range cfg.Seeds {
		u, ok := normalizeURL(s, nil)
		if !ok {
			return st, fmt.Errorf("invalid seed URL %q", s)
		}
		pu, _ := url.Parse(u)
		hosts[pu.Host] = true
		if !seen.TestAndAdd(u) {
			queue = append(queue, u)
			st.Discovered++
		}
	}

	c := &fetcher{cfg: cfg, robots: map[string]*robotsEntry{}, next: map[string]time.Time{}}
	jobs := make(chan string)
	results := make(chan result)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	for range cfg.Workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for u := range jobs {
				r := c.fetch(ctx, u)
				select {
				case results <- r:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	// On every exit path: stop workers, then wait for them to finish.
	defer func() { close(jobs); cancel(); wg.Wait() }()

	enqueue := func(links []string) {
		for _, l := range links {
			if c.follow(l, hosts) && !seen.TestAndAdd(l) {
				queue = append(queue, l)
				st.Discovered++
			}
		}
	}

	inFlight := 0
	for {
		// A nil channel blocks forever in select, which "switches off" the
		// send case when there is nothing to send or we have enough pages.
		var send chan string
		var nextURL string
		if len(queue) > 0 && st.Stored+inFlight < cfg.MaxPages {
			send, nextURL = jobs, queue[0]
		}
		if send == nil && inFlight == 0 {
			return st, nil // done: frontier empty or page budget reached
		}

		select {
		case send <- nextURL:
			queue[0] = "" // let GC reclaim the string
			queue = queue[1:]
			inFlight++
		case r := <-results:
			inFlight--
			switch {
			case r.robots:
				st.RobotsBlocked++
			case r.err != nil:
				st.Failed++
			case r.skip || r.page == nil:
				st.Skipped++
				enqueue(r.links) // "noindex" means don't store, not "don't follow"
			case r.page.URL != r.url && !c.follow(r.page.URL, hosts):
				st.Skipped++ // redirected outside the allowed hosts / prefixes
			case r.page.URL != r.url && seen.TestAndAdd(r.page.URL):
				st.Skipped++ // redirected to a page we already have / queued
			default:
				if err := emit(*r.page); err != nil {
					return st, err
				}
				st.Stored++
				enqueue(r.page.Links)
			}
		case <-ctx.Done():
			return st, ctx.Err()
		}
	}
}

func withDefaults(c Config) Config {
	if c.MaxPages <= 0 {
		c.MaxPages = 100
	}
	if c.Workers <= 0 {
		c.Workers = 8
	}
	if c.UserAgent == "" {
		c.UserAgent = "goseek-bot/0.1 (educational search engine project)"
	}
	if c.Timeout <= 0 {
		c.Timeout = 10 * time.Second
	}
	if c.MaxBodyBytes <= 0 {
		c.MaxBodyBytes = 2 << 20 // 2 MiB
	}
	if c.Client == nil {
		c.Client = &http.Client{Timeout: c.Timeout}
	}
	return c
}

// fetcher holds state shared by all workers.
type fetcher struct {
	cfg Config

	robotsMu sync.Mutex
	robots   map[string]*robotsEntry

	limitMu sync.Mutex
	next    map[string]time.Time // host -> earliest time of next request
}

type robotsEntry struct {
	once  sync.Once
	rules *robotsRules
}

func (f *fetcher) follow(u string, hosts map[string]bool) bool {
	for _, p := range f.cfg.Exclude {
		if strings.HasPrefix(u, p) {
			return false
		}
	}
	if len(f.cfg.Include) > 0 {
		ok := false
		for _, p := range f.cfg.Include {
			if strings.HasPrefix(u, p) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if f.cfg.SameHost {
		pu, err := url.Parse(u)
		if err != nil || !hosts[pu.Host] {
			return false
		}
	}
	return true
}

// wait blocks until we may send another request to host. Each caller
// reserves the next slot under the lock, then sleeps outside it, so workers
// hitting different hosts never block each other.
func (f *fetcher) wait(ctx context.Context, host string) error {
	f.limitMu.Lock()
	now := time.Now()
	at := f.next[host]
	if at.Before(now) {
		at = now
	}
	f.next[host] = at.Add(f.cfg.Delay)
	f.limitMu.Unlock()

	t := time.NewTimer(time.Until(at))
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// rulesFor fetches and caches robots.txt once per host. sync.Once makes
// concurrent workers wait for the single in-progress fetch instead of all
// downloading robots.txt at the same time.
func (f *fetcher) rulesFor(ctx context.Context, u *url.URL) *robotsRules {
	f.robotsMu.Lock()
	e, ok := f.robots[u.Host]
	if !ok {
		e = &robotsEntry{}
		f.robots[u.Host] = e
	}
	f.robotsMu.Unlock()

	e.once.Do(func() {
		e.rules = allowAll
		if f.wait(ctx, u.Host) != nil {
			return
		}
		robotsURL := u.Scheme + "://" + u.Host + "/robots.txt"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, robotsURL, nil)
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", f.cfg.UserAgent)
		resp, err := f.cfg.Client.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		switch {
		case resp.StatusCode >= 500:
			e.rules = disallowAll
		case resp.StatusCode == http.StatusOK:
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
			e.rules = parseRobots(string(body), f.cfg.UserAgent)
		}
	})
	return e.rules
}

func (f *fetcher) fetch(ctx context.Context, raw string) result {
	r := result{url: raw}
	u, err := url.Parse(raw)
	if err != nil {
		r.err = err
		return r
	}
	if !f.rulesFor(ctx, u).allowed(u.RequestURI()) {
		r.robots = true
		return r
	}
	if err := f.wait(ctx, u.Host); err != nil {
		r.err = err
		return r
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		r.err = err
		return r
	}
	req.Header.Set("User-Agent", f.cfg.UserAgent)
	req.Header.Set("Accept", "text/html")
	resp, err := f.cfg.Client.Do(req)
	if err != nil {
		r.err = err
		return r
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		r.err = fmt.Errorf("%s: HTTP %d", raw, resp.StatusCode)
		return r
	}
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt != "text/html" {
		r.skip = true
		return r
	}

	final, _ := normalizeURL(resp.Request.URL.String(), nil) // after redirects
	p, err := parseHTML(io.LimitReader(resp.Body, f.cfg.MaxBodyBytes), resp.Request.URL)
	if err != nil {
		r.err = err
		return r
	}
	if p.noindex || p.text == "" {
		r.skip, r.links = true, p.links
		return r
	}
	title := p.title
	if title == "" {
		title = final
	}
	r.page = &Page{URL: final, Title: title, Text: p.text, Links: p.links}
	return r
}

// ErrNoSeeds is returned by callers that validate input before crawling.
var ErrNoSeeds = errors.New("at least one seed URL is required")
