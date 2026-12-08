# goseek: study and interview guide

How to learn this codebase, explain it, and defend it in interviews.

## 1. Learn it in this order

Read each file top to bottom. Every package starts with a comment that explains the idea.
After each step, run its tests and change something to see what breaks.

| Day | Read | Then try |
|---|---|---|
| 1 | `internal/cache/lru.go` | Solve LeetCode 146 (LRU Cache) from memory |
| 2 | `internal/textproc/textproc.go` | Add a rule to `Stem`, watch `TestStem` |
| 3 | `internal/index/index.go`, `search.go` | Set `B = 0` and see which test fails, and why |
| 4 | `internal/trie/trie.go` | Solve LeetCode 208 (Implement Trie), then 1268 (Search Suggestions) |
| 5 | `internal/spell/spell.go` | Solve LeetCode 72 (Edit Distance) |
| 6 | `internal/bloom/bloom.go` | Derive the m and k formulas on paper |
| 7 | `internal/pagerank/pagerank.go` | Compute PageRank by hand for a 3-node graph |
| 8–9 | `internal/crawler/` | Draw the goroutine diagram from memory |
| 10 | `internal/engine`, `internal/server`, `cmd/goseek` | Add a new API endpoint with a test |

Then rebuild 2–3 components from scratch without looking. If you can't, you don't
understand them yet.

## 2. The 60-second pitch

> "I built a search engine from scratch in Go. A concurrent crawler fetches pages
> politely: it honours robots.txt, rate-limits per host, and dedups URLs with a Bloom
> filter. An indexer builds an inverted index and computes PageRank over the link
> graph. Queries are ranked with BM25 blended with PageRank, using a min-heap for
> top-K. On top of that: trie autocomplete, BK-tree spelling correction and an LRU
> cache. Queries take well under a millisecond on my index, and everything is tested,
> including race-detector runs of the concurrent crawler."

## 3. Questions you should expect, with answers

**Why an inverted index instead of scanning documents?**
Scanning is O(total text) per query. With an inverted index you only read the postings
lists of the query terms, which are usually a tiny fraction of the corpus.

**Explain BM25. Why not plain TF-IDF?**
TF-IDF grows linearly with term frequency, so keyword stuffing wins, and it ignores
length. BM25 saturates tf (controlled by k1) and normalises by document length
relative to the average (controlled by b).

**How do you get the top 10 out of 1 million matches?**
Min-heap of size K: push until full, then replace the root only if the new item beats
it. O(M log K). Alternative: quickselect, average O(M), but it doesn't support
streaming.

**Why a Bloom filter for visited URLs? What about false positives?**
Constant memory per item, about 1.2 bytes per URL at 1% error, versus around 100 bytes
for a string in a hash set. No false negatives, so we never fetch a page twice. A false
positive skips one page, which is acceptable for a crawler. Formulas:
m = −n·ln p / (ln 2)², k = (m/n)·ln 2.

**How does your crawler avoid races? How does it know when it's done?**
Only the coordinator goroutine touches the frontier and the Bloom filter. Workers
receive URLs on a channel and send results back. Done when the queue is empty and
the in-flight count is 0. Shared state (robots cache, rate limiter) is protected by
mutexes, and `sync.Once` ensures robots.txt is fetched once per host. Tests run with
`-race`.

**How is it polite?**
robots.txt (RFC 9309), a minimum delay per host (workers reserve a time slot under a
lock, then sleep outside it), an identifying User-Agent, request timeouts and body
size limits.

**How does autocomplete stay fast?**
A trie finds the prefix node in O(prefix length). Each node caches its top-K
completions (precomputed bottom-up), so there's no subtree walk at query time:
memory traded for latency. Real systems also rank by query logs, not corpus frequency.

**How does spelling correction work? Why a BK-tree?**
Levenshtein distance via DP. Comparing against every dictionary word is O(V·m·n).
A BK-tree uses the triangle inequality to prune subtrees. On the real vocabulary it
checks about 27% of words per lookup. Candidates are re-ranked with
transposition-aware distance. That distance can't be used inside the tree because it
isn't a true metric.

**Explain PageRank. What are dangling nodes?**
The random-surfer model, solved by power iteration. Dangling pages have no out-links
and would leak probability, so their mass is spread evenly over all pages. Scores sum
to 1 (there's a test for this).

**How would you scale this to a billion pages?** *(system design follow-up)*
* **Crawl:** distributed frontier (Kafka or a queue per host shard), URL dedup in a
  sharded key-value store, DNS caching, politeness enforced per host shard.
* **Index:** shard by document ID across many machines, each with its own postings.
  Queries scatter to all shards, and a broker merges each shard's top-K.
* **Storage:** compressed postings (delta + varint), memory-mapped files.
* **Ranking:** cheap first pass (BM25 with WAND pruning), then an expensive re-rank of
  the top few hundred.
* **Replication:** replicate shards for throughput and availability, cache at the
  broker for head queries.
* **Freshness:** separate real-time index for new pages, periodic merges.

**What would you do differently / what are the limitations?**
No phrase queries (needs positions), the whole index sits in memory, off-site
redirects still cost a request, the stemmer is simplified, and autocomplete ranks by
corpus frequency instead of user behaviour.

**What bugs did you hit?** *(behavioural, and these really happened while building it)*
1. Pages marked `noindex` were also not having their links followed. `noindex` and
   `nofollow` are separate rules. A test against a fake site caught it.
2. go.dev links redirected to other domains, and those pages were being stored despite
   the same-host setting. Fixed by checking the final URL after redirects. Also saw
   the crawl slow down because thousands of links were redirect-only, so I added
   `-exclude`.
3. Snippets for long pages showed no match, because only the first 20 KB of text was
   stored and the match was at character 74,286. Raised the limit and documented the
   trade-off (term positions are the real fix).
4. "channle" was corrected to "change" instead of "channel", because Levenshtein counts
   a swap as 2 edits. Fixed by re-ranking with transposition-aware distance.

## 4. Resume bullets

Use numbers you measured yourself. Re-run them after any change.

* Built a web search engine from scratch in **Go**: concurrent crawler (worker pool,
  robots.txt, per-host rate limiting, **Bloom filter** dedup), **inverted index** with
  **BM25 + PageRank** ranking, serving queries in **under 1 ms** over a crawled corpus
  of the Go documentation.
* Implemented **trie** autocomplete with cached top-K per node and **BK-tree** spelling
  correction that checks only **27%** of the vocabulary per lookup; thread-safe **O(1)
  LRU** query cache (**75 ns/op**).
* Tested every component (including race-detector runs of the concurrent crawler
  against a fake site) with CI on GitHub Actions; shipped as a single binary with
  an embedded web UI and Docker.
