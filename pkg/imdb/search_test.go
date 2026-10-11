package imdb

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestFallbackMergesAndRanksTitles(t *testing.T) {
	var mu sync.Mutex
	searches := make(map[string]int)
	details := make(map[string]int)
	titles := map[string]string{
		"tt1": "Silver Mountain",
		"tt2": "Silver Orchard",
		"tt3": "Orcherd Adventures",
	}
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("apikey") != "test-key" {
			t.Errorf("missing API key")
		}
		if query := q.Get("s"); query != "" {
			mu.Lock()
			searches[query]++
			mu.Unlock()
			if q.Get("y") != "2021" {
				t.Errorf("year = %q, want 2021", q.Get("y"))
			}
			switch query {
			case "Silver Orcherd":
				fmt.Fprint(w, `{"Response":"False","Error":"Movie not found!"}`)
			case "silver":
				fmt.Fprint(w, `{"Search":[{"Title":"Silver Mountain","imdbID":"tt1"},{"Title":"Silver Orchard","imdbID":"tt2"}]}`)
			case "orcherd":
				fmt.Fprint(w, `{"Search":[{"Title":"Orcherd Adventures","imdbID":"tt3"},{"Title":"Silver Orchard","imdbID":"tt2"}]}`)
			default:
				t.Errorf("unexpected search %q", query)
			}
			return
		}
		id := q.Get("i")
		mu.Lock()
		details[id]++
		mu.Unlock()
		if q.Get("plot") != "full" {
			t.Error("details request did not request full plot")
		}
		json.NewEncoder(w).Encode(Program{Title: titles[id], IMDBID: id, Plot: "Full plot"})
	})

	result, err := c.SearchWithFallback("Silver Orcherd", "2021")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Similar || len(result.Programs) != 3 || result.Programs[0].Title != "Silver Orchard" {
		t.Fatalf("expected three merged titles with Silver Orchard first: %+v", result)
	}
	for _, query := range []string{"Silver Orcherd", "silver", "orcherd"} {
		if searches[query] != 1 {
			t.Errorf("searches[%q] = %d, want 1", query, searches[query])
		}
	}
	for _, p := range result.Programs {
		if details[p.IMDBID] != 1 || p.Plot != "Full plot" {
			t.Errorf("details for %s: requests=%d, program=%+v", p.IMDBID, details[p.IMDBID], p)
		}
	}
}

func TestFullQueryMatchDoesNotUseFallback(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if query := r.URL.Query().Get("s"); query != "" {
			if query != "silver orchard" {
				t.Errorf("unexpected fallback query %q", query)
			}
			fmt.Fprint(w, `{"Search":[{"Title":"Silver Orchard","imdbID":"tt1"},{"Title":"Other","imdbID":"tt2"}]}`)
			return
		}
		json.NewEncoder(w).Encode(Program{IMDBID: r.URL.Query().Get("i")})
	})
	result, err := c.SearchWithFallback("silver orchard", "")
	if err != nil || result.Similar || len(result.Programs) != 2 || result.Programs[0].IMDBID != "tt1" {
		t.Fatalf("full-query results should retain order: %+v, err=%v", result, err)
	}
}

func TestFallbackBoundsRequests(t *testing.T) {
	query := "alpha beta gamma delta epsilon epsilon a"
	searches := make(map[string]int)
	var mu sync.Mutex
	detailRequests := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		word := r.URL.Query().Get("s")
		if word == query {
			fmt.Fprint(w, `{"Response":"False","Error":"Movie not found!"}`)
			return
		}
		if word != "" {
			searches[word]++
			var candidates []Program
			for i := range 10 {
				candidates = append(candidates, Program{Title: fmt.Sprintf("%s %d", word, i), IMDBID: fmt.Sprintf("%s-%d", word, i)})
			}
			json.NewEncoder(w).Encode(map[string]any{"Search": candidates})
			return
		}
		mu.Lock()
		detailRequests++
		mu.Unlock()
		json.NewEncoder(w).Encode(Program{IMDBID: r.URL.Query().Get("i")})
	})
	result, err := c.SearchWithFallback(query, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(searches) != 4 || searches["epsilon"] != 1 || searches["a"] != 0 || searches["beta"] != 0 {
		t.Fatalf("expected four distinct longest words: %v", searches)
	}
	if len(result.Programs) != 10 || detailRequests != 10 {
		t.Fatalf("results=%d, detail requests=%d, want ten each", len(result.Programs), detailRequests)
	}
}

func TestSearchFailuresAndEmptyResults(t *testing.T) {
	for _, tc := range []struct {
		name         string
		query        string
		initialError string
		wordError    string
		status       int
		wantError    string
		wantFallback bool
	}{
		{name: "single word typo", query: "orcherd", initialError: "Movie not found!"},
		{name: "no matching words", query: "silver orcherd", initialError: "Movie not found!", wordError: "Movie not found!", wantFallback: true},
		{name: "broad words", query: "silver orcherd", initialError: "Movie not found!", wordError: "Too many results.", wantFallback: true},
		{name: "invalid key", query: "silver orcherd", initialError: "Invalid API key!", wantError: "Invalid API key!"},
		{name: "rate limit", query: "silver orcherd", initialError: "Request limit reached!", wantError: "Request limit reached!"},
		{name: "HTTP failure", query: "silver orcherd", status: 503, wantError: "HTTP 503"},
		{name: "fallback error", query: "silver orcherd", initialError: "Movie not found!", wordError: "Request limit reached!", wantError: "Request limit reached!", wantFallback: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fallback := false
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.status != 0 {
					w.WriteHeader(tc.status)
					return
				}
				errorText := tc.initialError
				if r.URL.Query().Get("s") != tc.query {
					fallback = true
					errorText = tc.wordError
				}
				json.NewEncoder(w).Encode(map[string]string{"Response": "False", "Error": errorText})
			})
			result, err := c.SearchWithFallback(tc.query, "")
			if tc.wantError == "" && err != nil {
				t.Fatal(err)
			}
			if tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("err = %v, want %q", err, tc.wantError)
			}
			if fallback != tc.wantFallback || len(result.Programs) != 0 || result.Similar {
				t.Fatalf("fallback=%v, result=%+v", fallback, result)
			}
		})
	}
}

func TestUnicodeTitleRanking(t *testing.T) {
	programs := []Program{{IMDBID: "a", Title: "Amélie Goes Home"}, {IMDBID: "b", Title: "AMÉLIE"}}
	rankTitles(programs, "amélia")
	if programs[0].IMDBID != "b" {
		t.Fatalf("expected Amélie first: %v", programs)
	}
}
