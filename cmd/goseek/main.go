// Command goseek is a small web search engine.
//
//	goseek crawl  -seed https://go.dev/doc/ -max 500 -out data/pages.jsonl
//	goseek index  -in data/pages.jsonl -out data/index.gob
//	goseek serve  -index data/index.gob -addr :8080
//	goseek search -index data/index.gob "goroutine scheduler"
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"goseek/internal/crawler"
	"goseek/internal/engine"
	"goseek/internal/index"
	"goseek/internal/pagerank"
	"goseek/internal/server"
	"goseek/web"
)

const usage = `goseek: a web search engine built from scratch

Usage:
  goseek crawl  [flags]           crawl the web into a JSONL file
  goseek index  [flags]           build the search index from crawled pages
  goseek serve  [flags]           run the web UI and JSON API
  goseek search [flags] <query>   search from the terminal

Run "goseek <command> -h" for the flags of each command.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	// Ctrl-C cancels the context so every command can stop cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch os.Args[1] {
	case "crawl":
		err = cmdCrawl(ctx, os.Args[2:])
	case "index":
		err = cmdIndex(os.Args[2:])
	case "serve":
		err = cmdServe(ctx, os.Args[2:])
	case "search":
		err = cmdSearch(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// listFlag lets a flag be given several times: -seed a -seed b.
type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func cmdCrawl(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("crawl", flag.ExitOnError)
	var seeds, include, exclude listFlag
	fs.Var(&seeds, "seed", "start URL (repeatable)")
	fs.Var(&include, "include", "only follow URLs starting with this prefix (repeatable)")
	fs.Var(&exclude, "exclude", "never follow URLs starting with this prefix (repeatable)")
	maxPages := fs.Int("max", 200, "maximum pages to store")
	workers := fs.Int("workers", 8, "concurrent fetchers")
	delay := fs.Duration("delay", 500*time.Millisecond, "minimum delay between requests to one host")
	sameHost := fs.Bool("same-host", true, "only follow links on the seed hosts")
	out := fs.String("out", "data/pages.jsonl", "output file")
	fs.Parse(args)
	if len(seeds) == 0 {
		return crawler.ErrNoSeeds
	}

	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)

	start := time.Now()
	n := 0
	st, err := crawler.Crawl(ctx, crawler.Config{
		Seeds: seeds, Include: include, Exclude: exclude, MaxPages: *maxPages, Workers: *workers,
		Delay: *delay, SameHost: *sameHost,
	}, func(p crawler.Page) error {
		n++
		if n%25 == 0 || n == 1 {
			fmt.Fprintf(os.Stderr, "[%5d] %s\n", n, p.URL)
		}
		return enc.Encode(p)
	})
	if ferr := w.Flush(); ferr != nil && err == nil {
		err = ferr
	}
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "interrupted: keeping pages crawled so far")
		err = nil
	}
	el := time.Since(start)
	fmt.Fprintf(os.Stderr, "\nstored %d pages in %s (%.1f pages/s) | failed %d | robots-blocked %d | skipped %d | discovered %d URLs | bloom filter %d KB\n",
		st.Stored, el.Round(time.Millisecond), float64(st.Stored)/el.Seconds(),
		st.Failed, st.RobotsBlocked, st.Skipped, st.Discovered, st.BloomBytes/1024)
	return err
}

func cmdIndex(args []string) error {
	fs := flag.NewFlagSet("index", flag.ExitOnError)
	in := fs.String("in", "data/pages.jsonl", "crawled pages (JSONL)")
	out := fs.String("out", "data/index.gob", "index file to write")
	minFreq := fs.Uint("min-word-freq", 2, "drop autocomplete/spelling words seen fewer times than this")
	fs.Parse(args)

	f, err := os.Open(*in)
	if err != nil {
		return err
	}
	defer f.Close()

	start := time.Now()
	ix := index.New()
	ids := map[string]int{}
	var outlinks [][]string
	dec := json.NewDecoder(bufio.NewReader(f)) // streams: never loads the whole file
	for {
		var p crawler.Page
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return fmt.Errorf("%s: %w", *in, err)
		}
		if _, dup := ids[p.URL]; dup {
			continue
		}
		ids[p.URL] = int(ix.Add(p.URL, p.Title, p.Text))
		outlinks = append(outlinks, p.Links)
	}
	if len(ix.Docs) == 0 {
		return fmt.Errorf("%s contains no pages; run 'goseek crawl' first", *in)
	}
	ix.PruneWords(uint32(*minFreq))
	built := time.Since(start)

	// Link graph: keep only edges between pages we actually crawled.
	graph := make([][]int, len(outlinks))
	edges := 0
	for i, ls := range outlinks {
		for _, l := range ls {
			if j, ok := ids[l]; ok {
				graph[i] = append(graph[i], j)
				edges++
			}
		}
	}
	prStart := time.Now()
	pr := pagerank.Compute(graph, pagerank.Options{})
	if err := ix.SetPageRank(pr.Scores); err != nil {
		return err
	}
	prTime := time.Since(prStart)

	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	if err := ix.Save(*out); err != nil {
		return err
	}
	info, _ := os.Stat(*out)
	fmt.Fprintf(os.Stderr, "indexed %d docs, %d terms, %d autocomplete words in %s\n",
		len(ix.Docs), len(ix.Postings), len(ix.Words), built.Round(time.Millisecond))
	fmt.Fprintf(os.Stderr, "pagerank: %d edges, converged in %d iterations (%s)\n",
		edges, pr.Iterations, prTime.Round(time.Microsecond))
	fmt.Fprintf(os.Stderr, "wrote %s (%.1f MB)\n", *out, float64(info.Size())/1e6)
	return nil
}

func loadEngine(path string, cacheSize int) (*engine.Engine, error) {
	ix, err := index.Load(path)
	if err != nil {
		return nil, fmt.Errorf("load index (run 'goseek index' first): %w", err)
	}
	return engine.New(ix, cacheSize), nil
}

func cmdServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	idx := fs.String("index", "data/index.gob", "index file")
	addr := fs.String("addr", ":8080", "listen address (the PORT env var overrides the port)")
	cacheSize := fs.Int("cache", 1000, "LRU cache capacity (queries)")
	fs.Parse(args)
	if p := os.Getenv("PORT"); p != "" { // free hosts like Render set PORT
		*addr = ":" + p
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	start := time.Now()
	e, err := loadEngine(*idx, *cacheSize)
	if err != nil {
		return err
	}
	st := e.Stats()
	log.Info("index loaded", "docs", st.Documents, "terms", st.Terms, "took", time.Since(start).Round(time.Millisecond))

	srv := &http.Server{
		Addr:              *addr,
		Handler:           server.New(e, web.FS(), log),
		ReadHeaderTimeout: 5 * time.Second, // protects against slow-loris clients
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("listening", "url", "http://localhost"+displayPort(*addr))

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		// Graceful shutdown: stop accepting, let in-flight requests finish.
		log.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	}
}

func displayPort(addr string) string {
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[i:]
	}
	return addr
}

func cmdSearch(args []string) error {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	idx := fs.String("index", "data/index.gob", "index file")
	n := fs.Int("n", 10, "number of results")
	fs.Parse(args)
	q := strings.Join(fs.Args(), " ")
	if q == "" {
		return errors.New("usage: goseek search [-index file] <query>")
	}
	e, err := loadEngine(*idx, 1)
	if err != nil {
		return err
	}
	r := e.Search(q, 1, *n)
	if r.SearchedFor != "" {
		fmt.Printf("No results for %q. Showing results for %q.\n", q, r.SearchedFor)
	} else if r.DidYouMean != "" {
		fmt.Printf("Did you mean: %s\n", r.DidYouMean)
	}
	fmt.Printf("%d results (%.2f ms)\n\n", r.Total, r.TookMs)
	for i, h := range r.Results {
		fmt.Printf("%2d. %s\n    %s\n    %s\n    score=%.3f bm25=%.3f pagerank=%.2e\n\n",
			i+1, h.Title, h.URL, h.Snippet, h.Score, h.BM25, h.PageRank)
	}
	return nil
}
