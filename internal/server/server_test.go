package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"goseek/internal/engine"
	"goseek/internal/index"
)

func newServer(t *testing.T) *httptest.Server {
	ix := index.New()
	ix.Add("https://x/1", "Binary search", "Binary search halves the search space every step.")
	ix.Add("https://x/2", "Hash maps", "Hash maps give constant time lookups on average.")
	ui := fstest.MapFS{"index.html": {Data: []byte("<html>goseek ui</html>")}}
	srv := httptest.NewServer(New(engine.New(ix, 10), ui, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string, into any) *http.Response {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if into != nil {
		if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
			t.Fatalf("%s: bad JSON: %v", url, err)
		}
	}
	return resp
}

func TestSearchAPI(t *testing.T) {
	srv := newServer(t)
	var r engine.Response
	resp := get(t, srv.URL+"/api/search?q=binary+search&size=5", &r)
	if resp.StatusCode != 200 || r.Total != 1 || r.Results[0].Title != "Binary search" || r.PageSize != 5 {
		t.Fatalf("status %d, body %+v", resp.StatusCode, r)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestSearchAPIMissingQuery(t *testing.T) {
	var body map[string]string
	if resp := get(t, newServer(t).URL+"/api/search", &body); resp.StatusCode != 400 || body["error"] == "" {
		t.Errorf("status %d body %v", resp.StatusCode, body)
	}
}

func TestSuggestAPI(t *testing.T) {
	var s []string
	get(t, newServer(t).URL+"/api/suggest?q=bin", &s)
	if len(s) != 1 || s[0] != "binary" {
		t.Errorf("suggest = %v", s)
	}
	var empty []string
	get(t, newServer(t).URL+"/api/suggest?q=zzz", &empty)
	if empty == nil || len(empty) != 0 {
		t.Errorf("want [] not null, got %v", empty)
	}
}

func TestStatsAndUI(t *testing.T) {
	srv := newServer(t)
	var st engine.Stats
	get(t, srv.URL+"/api/stats", &st)
	if st.Documents != 2 {
		t.Errorf("stats = %+v", st)
	}
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "goseek ui") {
		t.Errorf("UI not served: %q", b)
	}
	if resp := get(t, srv.URL+"/api/search?q=x", nil); resp.StatusCode != 200 {
		t.Errorf("status %d", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/search?q=x", nil)
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST should be rejected, got %d", resp.StatusCode)
	}
}
