# goseek

**Live demo:** https://goseek.onrender.com — try `gorutine chanel` (a typo on purpose) or
`garbage collector`, and open "why this rank?" on a result. It searches ~500 pages of Go
documentation crawled into the committed index. Hosted on Render's free plan, so the first
load after it has been idle takes 30–60 s.

A web search engine built from scratch in Go: a polite concurrent crawler,
an inverted index with BM25 ranking, PageRank, trie autocomplete, BK-tree spelling
correction and an LRU query cache, served through a JSON API and a web UI.

The only dependency is `golang.org/x/net/html` (the Go team's HTML parser). Everything
else (index, ranking, Bloom filter, trie, BK-tree, LRU cache, PageRank) is
implemented here, with tests.

![goseek screenshot](docs/screenshot.jpg)

## Features

| Area | What it does |
|---|---|
| **Crawler** | Worker pool + single coordinator goroutine, per-host rate limiting, `robots.txt` (RFC 9309: groups, `Allow`/`Disallow`, `*`, `$`, longest match), `<meta robots noindex/nofollow>`, URL canonicalisation, Bloom-filter dedup, redirect dedup, graceful Ctrl-C |
| **Index** | Inverted index (term → postings), simplified Porter stemmer, stopwords, title boosting, gzip+gob persistence with atomic writes |
| **Ranking** | BM25 (k1=1.2, b=0.75) blended with PageRank; top-K with a bounded min-heap |
| **PageRank** | Power iteration with damping 0.85 and dangling-node handling |
| **Autocomplete** | Trie with per-node cached top-K completions, multi-word queries |
| **Spelling** | Levenshtein + BK-tree candidate search, transposition-aware ranking; auto-corrects zero-result queries ("Showing results for…") or suggests "Did you mean…" |
| **Caching** | Generic, thread-safe O(1) LRU cache (hash map + doubly linked list) |
| **Serving** | `net/http` JSON API, request logging middleware, timeouts, graceful shutdown, UI embedded in the binary with `go:embed` |

## Architecture

```mermaid
flowchart LR
    subgraph Crawl
      S[Seeds] --> C[Coordinator]
      C -- jobs --> W[Workers x N]
      W -- robots.txt + rate limit + fetch + parse --> C
      C -- Bloom filter dedup --> C
    end
    C --> J[(pages.jsonl)]
    J --> I[Indexer]
    I --> PR[PageRank]
    I --> X[(index.gob)]
    PR --> X
    X --> E[Engine]
    E --> T[Trie]
    E --> B[BK-tree]
    E --> L[LRU cache]
    E --> API[HTTP API + Web UI]
```

The pipeline has three separate stages (crawl → index → serve), connected by files.
Each stage can be re-run on its own, e.g. re-index with a new ranking formula
without re-crawling.

## Ranking

For a query with terms *t*, each matching document *d* gets:

```
BM25(d) = Σ_t  IDF(t) · tf·(k1+1) / (tf + k1·(1 − b + b·|d|/avgdl))
IDF(t)  = ln(1 + (N − df + 0.5) / (df + 0.5))

score(d) = BM25(d) · (1 + 0.5 · PageRank(d) / maxPageRank)
```

* **IDF:** rare words matter more than common ones.
* **tf saturation (k1):** the 10th occurrence of a word adds far less than the 1st.
* **Length normalisation (b):** long pages don't win just by containing more words.
* **PageRank is multiplicative:** it can reorder relevant pages but never makes an
  irrelevant page (BM25 = 0) appear.

Title words count 3× (a simple form of field weighting). Click "why this rank?" under
any result in the UI to see its score breakdown.

## Data structures and complexity

| Component | Structure | Cost |
|---|---|---|
| Query | Postings lists of the query terms | O(Σ postings of query terms) |
| Top-K results | Min-heap of size K | O(M log K) for M matches, vs O(M log M) to sort |
| URL dedup | Bloom filter, k hashes via double hashing | O(k) per URL, ~1.2 bytes/URL at 1% FP |
| Autocomplete | Trie with cached top-K per node | O(prefix length) per lookup |
| Spelling | BK-tree over Levenshtein distance | visits ~27% of the vocabulary (measured) |
| Edit distance | DP with two rolling rows | O(m·n) time, O(min(m,n)) memory |
| Query cache | Hash map + doubly linked list | O(1) get/put |
| PageRank | Adjacency lists, power iteration | O(iterations · (N + E)) |

## Measured performance

Apple M1, Go 1.27. Measured on this machine; reproduce with `make bench` and the commands below.

| What | Result |
|---|---|
| Crawl | 500 pages of go.dev in 2 min 34 s (3.2 pages/s, the 250 ms politeness delay is the bottleneck); 3,432 unique URLs tracked in a 29 KB Bloom filter |
| Index build | 500 pages → 24,062 terms in 198 ms; index file 2.0 MB |
| PageRank | 10,271 links, converged in 13 iterations in 0.59 ms |
| Query latency, real index | 0.03–0.15 ms uncached; ~2–3 ms when spelling correction runs |
| Query latency, synthetic | 0.31 ms over 10,000 docs × 200 words (`BenchmarkSearch`) |
| LRU cache get+put | 75 ns/op |
| Bloom filter | 0.96% observed false-positive rate at a 1% target (50k items, 59 KB) |
| BK-tree | Visits 27% of a 12,618-word vocabulary per lookup (≈3.7× fewer distance computations than brute force) |

## Quick start

Requires Go 1.27+.

```bash
make test                                   # vet + all tests with the race detector
make crawl MAX=300                          # crawl go.dev docs into data/pages.jsonl
make index                                  # build data/index.gob
make serve                                  # http://localhost:8080
```

Or by hand:

```bash
go build -o bin/goseek ./cmd/goseek
./bin/goseek crawl -seed https://go.dev/doc/ -include https://go.dev/ \
    -exclude https://go.dev/issue -max 300 -delay 250ms
./bin/goseek index
./bin/goseek search "garbage collector"
./bin/goseek serve
```

Crawl any site you're allowed to: `-seed` and `-include` / `-exclude` (all repeatable)
choose what to follow. Keep `-delay` polite.

### Docker

```bash
docker compose up --build    # serves data/index.gob on http://localhost:8080
```

### Deploying for free

[`render.yaml`](render.yaml) deploys the image to Render's free plan (New → Blueprint →
this repo). No database or secrets: the image carries the index and is read-only. Render
sets `PORT`, which `serve` uses instead of `-addr`. Free instances sleep when idle, so the
first request after a while takes 30–60 s.

## HTTP API

| Endpoint | Description |
|---|---|
| `GET /api/search?q=goroutine&page=1&size=10` | Ranked results with snippets, total, timing, `did_you_mean` / `searched_for`, `cached` |
| `GET /api/suggest?q=garbage%20col&k=8` | Autocomplete for the last word, e.g. `["garbage collector", "garbage collection"]` |
| `GET /api/stats` | Documents, terms, postings, cache hit rate |
| `GET /healthz` | Liveness check |

## Project layout

```
cmd/goseek/         CLI: crawl, index, serve, search
internal/crawler/   concurrent crawler, robots.txt, HTML parsing, URL normalisation
internal/bloom/     Bloom filter
internal/textproc/  tokenizer, stopwords, stemmer
internal/index/     inverted index, BM25, top-K heap, snippets, persistence
internal/pagerank/  PageRank
internal/trie/      autocomplete trie
internal/spell/     Levenshtein, transposition distance, BK-tree
internal/cache/     generic LRU cache
internal/engine/    combines index + trie + BK-tree + cache
internal/server/    HTTP handlers and middleware
web/static/         UI (plain HTML/CSS/JS, embedded into the binary)
```

## Design decisions and trade-offs

* **One coordinator goroutine owns the frontier and Bloom filter**, so they need no locks.
  Workers only share the robots.txt cache (`sync.Once` per host) and the rate limiter.
  Crawl termination is simple to reason about: stop when the queue is empty and
  nothing is in flight.
* **Bloom filter instead of a set:** constant memory per URL. A false positive only means
  one page is skipped, an acceptable cost for a crawler.
* **Term-at-a-time scoring with a hash-map accumulator:** simple and fast at this scale.
  Large engines use document-at-a-time with WAND/BlockMax pruning to skip documents
  that can't reach the top K.
* **Whole index in memory:** fine for thousands of pages. Beyond that, postings would be
  stored on disk with delta + varint compression and memory-mapped.
* **OR semantics:** documents matching more query terms naturally score higher via BM25.
* **Snippets come from stored text (up to 100 KB per page).** Storing term positions would
  allow exact phrase queries and better snippets at the cost of a larger index.
* **Off-site redirects are dropped.** They still cost one request each, so `-exclude` keeps
  the crawler away from known redirect-only paths.

## Future work

Phrase queries (positional index), postings compression, sharding the index across
nodes with scatter-gather queries, incremental re-crawling with `If-Modified-Since`,
near-duplicate detection with SimHash.

## Reproducing the numbers

```bash
make bench
go test -v -run 'FalsePositive|BKTree' ./internal/bloom ./internal/spell
```
