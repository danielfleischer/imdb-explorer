package imdb

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// newTestClient returns a Client pointed at a test server whose handler is h.
func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClient("test-key")
	c.BaseURL = srv.URL + "/"
	return c
}

func TestSearch(t *testing.T) {
	var gotQuery url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		w.Write([]byte(`{"Search":[{"imdbID":"tt1"},{"imdbID":"tt2"}]}`))
	})

	ids, err := c.Search("the matrix", "1999")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if want := []string{"tt1", "tt2"}; len(ids) != 2 || ids[0] != want[0] || ids[1] != want[1] {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	if gotQuery.Get("s") != "the matrix" || gotQuery.Get("y") != "1999" || gotQuery.Get("apikey") != "test-key" {
		t.Errorf("unexpected query params: %v", gotQuery)
	}
}

func TestSearchNoResults(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"Response":"False","Error":"Movie not found!"}`))
	})
	ids, err := c.Search("nonexistent", "")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(ids) != 0 {
		t.Fatalf("ids = %v, want empty", ids)
	}
}

func TestProgramInfo(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("i"); got != "tt1" {
			t.Errorf("i = %q, want tt1", got)
		}
		w.Write([]byte(`{"Title":"The Matrix","Year":"1999","imdbID":"tt1","Type":"movie"}`))
	})
	p, err := c.ProgramInfo("tt1")
	if err != nil {
		t.Fatalf("ProgramInfo: %v", err)
	}
	if p.Title != "The Matrix" || p.IMDBID != "tt1" || p.Type != "movie" {
		t.Fatalf("unexpected program: %+v", p)
	}
}

func TestEpisodes(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("i") != "tt99" || q.Get("Season") != "2" {
			t.Errorf("unexpected query: %v", q)
		}
		w.Write([]byte(`{"Title":"Show","Season":"2","Episodes":[{"Title":"Ep1","imdbID":"e1"},{"Title":"Ep2","imdbID":"e2"}],"Response":"True"}`))
	})
	eps, err := c.Episodes("tt99", "2")
	if err != nil {
		t.Fatalf("Episodes: %v", err)
	}
	if len(eps) != 2 || eps[0].Title != "Ep1" || eps[1].IMDBID != "e2" {
		t.Fatalf("unexpected episodes: %+v", eps)
	}
}

// TestSearchWithDetailsOrder verifies that concurrent detail fetches are
// reassembled in the original search order. Run with -race.
func TestSearchWithDetailsOrder(t *testing.T) {
	order := []string{"tt1", "tt2", "tt3", "tt4", "tt5"}
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if s := q.Get("s"); s != "" {
			// Search request.
			w.Write([]byte(`{"Search":[{"imdbID":"tt1"},{"imdbID":"tt2"},{"imdbID":"tt3"},{"imdbID":"tt4"},{"imdbID":"tt5"}]}`))
			return
		}
		// Detail request: echo the requested id back as the title.
		id := q.Get("i")
		w.Write([]byte(`{"Title":"` + id + `","imdbID":"` + id + `"}`))
	})

	programs, err := c.SearchWithDetails("anything", "")
	if err != nil {
		t.Fatalf("SearchWithDetails: %v", err)
	}
	if len(programs) != len(order) {
		t.Fatalf("got %d programs, want %d", len(programs), len(order))
	}
	for i, want := range order {
		if programs[i].IMDBID != want {
			t.Errorf("position %d: got %s, want %s", i, programs[i].IMDBID, want)
		}
	}
}
