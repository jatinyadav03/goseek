// goseek web UI: plain JavaScript, no build step.
const $ = (id) => document.getElementById(id);
const input = $("q"), list = $("suggest"), form = $("form");
const PAGE_SIZE = 10;
let state = { q: "", page: 1 };
let active = -1;          // highlighted suggestion index
let suggestTimer = null;
let suggestSeq = 0;       // ignore out-of-order autocomplete responses

// Always escape page text before inserting it: crawled pages are untrusted
// input, and inserting raw text as HTML would allow XSS.
const esc = (s) => s.replace(/[&<>"']/g, (c) =>
  ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

// Highlight words that start with a query stem ("run" highlights "running").
function highlight(text, terms) {
  const safe = esc(text);
  if (!terms || !terms.length) return safe;
  const alts = terms.map((t) => t.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|");
  return safe.replace(new RegExp(`\\b(${alts})[\\p{L}\\p{N}]*`, "giu"), "<mark>$&</mark>");
}

// ---------- autocomplete ----------
input.addEventListener("input", () => {
  clearTimeout(suggestTimer);
  suggestTimer = setTimeout(loadSuggestions, 120); // debounce: one request per pause
});

async function loadSuggestions() {
  const q = input.value;
  const seq = ++suggestSeq;
  if (!q.trim()) return hideSuggestions();
  const res = await fetch(`/api/suggest?q=${encodeURIComponent(q)}&k=8`);
  const items = await res.json();
  if (seq !== suggestSeq) return; // a newer keystroke already won
  active = -1;
  if (!items.length) return hideSuggestions();
  const typed = q.toLowerCase();
  list.innerHTML = items.map((s, i) => {
    const head = s.startsWith(typed) ? esc(s.slice(0, typed.length)) : "";
    const tail = esc(s.slice(head ? typed.length : 0));
    return `<li role="option" data-i="${i}" data-v="${esc(s)}">${head}<b>${tail}</b></li>`;
  }).join("");
  list.hidden = false;
}

function hideSuggestions() { list.hidden = true; list.innerHTML = ""; active = -1; }

function moveActive(delta) {
  const items = [...list.children];
  if (!items.length) return;
  active = (active + delta + items.length) % items.length;
  items.forEach((li, i) => li.setAttribute("aria-selected", i === active));
  input.value = items[active].dataset.v;
}

input.addEventListener("keydown", (e) => {
  if (list.hidden) return;
  if (e.key === "ArrowDown") { e.preventDefault(); moveActive(1); }
  else if (e.key === "ArrowUp") { e.preventDefault(); moveActive(-1); }
  else if (e.key === "Escape") hideSuggestions();
});

list.addEventListener("mousedown", (e) => {
  const li = e.target.closest("li");
  if (!li) return;
  e.preventDefault();
  input.value = li.dataset.v;
  run(input.value, 1);
});
input.addEventListener("blur", () => setTimeout(hideSuggestions, 100));

// ---------- search ----------
form.addEventListener("submit", (e) => { e.preventDefault(); run(input.value, 1); });
$("prev").onclick = () => run(state.q, state.page - 1);
$("next").onclick = () => run(state.q, state.page + 1);

async function run(q, page, push = true) {
  q = q.trim();
  hideSuggestions();
  clearTimeout(suggestTimer);
  suggestSeq++;
  if (!q) return;
  state = { q, page };
  input.value = q;
  if (push) history.pushState(state, "", `?q=${encodeURIComponent(q)}&page=${page}`);
  $("top").classList.remove("home");

  const res = await fetch(`/api/search?q=${encodeURIComponent(q)}&page=${page}&size=${PAGE_SIZE}`);
  const data = await res.json();
  render(data);
  window.scrollTo(0, 0);
}

function render(d) {
  const meta = $("meta");
  let html = `About ${d.total.toLocaleString()} result${d.total === 1 ? "" : "s"} · ${d.took_ms.toFixed(2)} ms` +
    (d.cached ? " · <span title='served from the LRU cache'>cached</span>" : "");
  if (d.searched_for) {
    html += `<br>Showing results for <a data-q="${esc(d.searched_for)}">${esc(d.searched_for)}</a>. No results for “${esc(d.query)}”.`;
  } else if (d.did_you_mean) {
    html += `<br>Did you mean: <a data-q="${esc(d.did_you_mean)}">${esc(d.did_you_mean)}</a>?`;
  }
  meta.innerHTML = html;
  meta.hidden = false;
  meta.querySelectorAll("a[data-q]").forEach((a) => (a.onclick = () => run(a.dataset.q, 1)));

  $("results").innerHTML = d.results.length
    ? d.results.map((r) => `
      <li>
        <div class="url">${esc(r.url)}</div>
        <a class="title" href="${esc(r.url)}" target="_blank" rel="noopener noreferrer">${highlight(r.title, d.terms)}</a>
        <p class="snippet">${highlight(r.snippet, d.terms)}</p>
        <details><summary>why this rank?</summary>
          score ${r.score.toFixed(3)} = BM25 ${r.bm25.toFixed(3)} × (1 + 0.5 × normalised PageRank) · PageRank ${r.pagerank.toExponential(2)}
        </details>
      </li>`).join("")
    : `<li class="empty">No pages match <b>${esc(d.query)}</b>.</li>`;

  const pages = Math.ceil(d.total / d.page_size);
  $("pager").hidden = pages <= 1;
  $("prev").disabled = d.page <= 1;
  $("next").disabled = d.page >= Math.min(pages, 100);
  $("pageinfo").textContent = `Page ${d.page} of ${pages}`;
}

window.addEventListener("popstate", () => fromURL());
function fromURL() {
  const p = new URLSearchParams(location.search);
  if (p.get("q")) run(p.get("q"), Number(p.get("page")) || 1, false);
}

// footer stats
fetch("/api/stats").then((r) => r.json()).then((s) => {
  $("stats").textContent = `${s.documents.toLocaleString()} pages · ${s.terms.toLocaleString()} terms · ` +
    `${s.postings.toLocaleString()} postings indexed`;
}).catch(() => {});
fromURL();
