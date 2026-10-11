package main

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danielfleischer/imdb-explorer/pkg/imdb"
)

func newTestModel() model {
	return model{
		client:       imdb.NewClient("test"),
		table:        builtShowsTable(nil),
		programs:     nil,
		programCache: make(map[string]imdb.Program),
		state:        stateLoading,
	}
}

func TestSeeAlsoHint(t *testing.T) {
	m := newTestModel()
	m.query = "silver orcherd"
	updated, _ := m.Update(searchResultsMsg{
		programs: []imdb.Program{{Title: "Silver Orchard", IMDBID: "tt1"}},
		similar:  true,
	})
	m = updated.(model)
	if !strings.Contains(m.View(), `See also: titles similar to "silver orcherd"`) {
		t.Fatalf("missing fallback hint: %s", m.View())
	}
	updated, _ = m.Update(searchResultsMsg{programs: m.programs})
	if strings.Contains(updated.(model).View(), "See also:") {
		t.Fatal("normal results retained the fallback hint")
	}
}

func TestEmptySearchRemainsUsable(t *testing.T) {
	for _, searchErr := range []error{nil, errors.New("Invalid API key!")} {
		m := newTestModel()
		m.query = "silver orcherd"
		m.showDetails = true
		updated, cmd := m.Update(searchResultsMsg{err: searchErr})
		m = updated.(model)
		if cmd != nil || m.state != stateList {
			t.Fatalf("empty search should allow retry: state=%v, cmd=%v", m.state, cmd)
		}
		want := "No titles found"
		if searchErr != nil {
			want = "Search failed: Invalid API key!"
		}
		if !strings.Contains(m.View(), want) {
			t.Fatalf("missing message %q: %s", want, m.View())
		}
		for _, key := range []tea.KeyMsg{keyPress("r"), keyPress("n"), keyPress("p"), {Type: tea.KeyEnter}, {Type: tea.KeyTab}} {
			updated, cmd = m.Update(key)
			m = updated.(model)
			if cmd != nil {
				t.Fatalf("empty table key %q produced a command", key.String())
			}
		}
		updated, _ = m.Update(keyPress("s"))
		if updated.(model).state != stateNewQuery {
			t.Fatal("cannot start a new query after empty/error results")
		}
	}
}

func keyPress(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// searchResultsMsg should populate the table and move to the list view.
func TestSearchResultsTransition(t *testing.T) {
	m := newTestModel()
	progs := []imdb.Program{
		{Title: "The Matrix", IMDBID: "tt1", Type: "movie"},
		{Title: "The Matrix Reloaded", IMDBID: "tt2", Type: "movie"},
	}
	updated, _ := m.Update(searchResultsMsg{programs: progs})
	m = updated.(model)

	if m.state != stateList {
		t.Fatalf("state = %d, want stateList (%d)", m.state, stateList)
	}
	if len(m.programs) != 2 {
		t.Fatalf("programs = %d, want 2", len(m.programs))
	}
}

// Pressing "s" from the list should enter the new-query state.
func TestNewQueryTransition(t *testing.T) {
	m := newTestModel()
	m.state = stateList
	updated, _ := m.Update(keyPress("s"))
	m = updated.(model)
	if m.state != stateNewQuery {
		t.Fatalf("state = %d, want stateNewQuery (%d)", m.state, stateNewQuery)
	}
}

// Selecting a series with enter should open the episode-options screen.
func TestEnterSeriesShowsOptions(t *testing.T) {
	m := newTestModel()
	m.programs = []imdb.Program{{Title: "Show", IMDBID: "tt9", Type: "series", Seasons: "3"}}
	m.table = builtShowsTable(m.programs)
	m.state = stateList

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(model)
	if m.state != stateEpisodeOptions {
		t.Fatalf("state = %d, want stateEpisodeOptions (%d)", m.state, stateEpisodeOptions)
	}
	if m.selectedProgram.IMDBID != "tt9" {
		t.Fatalf("selectedProgram = %q, want tt9", m.selectedProgram.IMDBID)
	}
}

// detailsMsg should cache the fetched details keyed by IMDB ID.
func TestDetailsMsgCaches(t *testing.T) {
	m := newTestModel()
	updated, _ := m.Update(detailsMsg{imdbID: "tt1", details: imdb.Program{Title: "Cached"}})
	m = updated.(model)
	if got, ok := m.programCache["tt1"]; !ok || got.Title != "Cached" {
		t.Fatalf("cache[tt1] = %+v (ok=%v), want Title Cached", got, ok)
	}
}
