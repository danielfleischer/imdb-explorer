package imdb

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxFallbackWords   = 4
	maxFallbackResults = 10
)

var errTooManyResults = errors.New("too many search results")

// SearchResult includes full program details and whether word searches were
// used to find similar titles instead of matches for the original query.
type SearchResult struct {
	Programs []Program
	Similar  bool
}

func (c *Client) searchTitles(title, year string) ([]Program, error) {
	var result struct {
		Search   []Program
		Response string
		Error    string
	}
	if err := c.get(url.Values{"s": {title}, "y": {year}}, &result); err != nil {
		return nil, err
	}
	if result.Response == "False" {
		switch result.Error {
		case "Movie not found!":
			return nil, nil
		case "Too many results.":
			return nil, errTooManyResults
		default:
			return nil, fmt.Errorf("OMDB search: %s", result.Error)
		}
	}
	return result.Search, nil
}

// SearchWithFallback first searches the full title. On an empty result it
// searches up to four distinct words (at least three characters long), merges
// the first page of each search, and ranks by similarity to the original title.
// Only the ten best fallback matches have their full details fetched.
func (c *Client) SearchWithFallback(title, year string) (SearchResult, error) {
	matches, err := c.searchTitles(title, year)
	if err != nil {
		return SearchResult{}, err
	}
	similar := false
	if len(matches) == 0 {
		matches, err = c.similarTitles(title, year)
		if err != nil {
			return SearchResult{}, err
		}
		similar = len(matches) > 0
	}
	programs, err := c.fetchProgramDetails(matches)
	if err != nil {
		return SearchResult{}, err
	}
	return SearchResult{Programs: programs, Similar: similar}, nil
}

func (c *Client) similarTitles(title, year string) ([]Program, error) {
	words := titleWords(title)
	// A single word cannot broaden the original search.
	if len(words) < 2 {
		return nil, nil
	}
	sort.SliceStable(words, func(i, j int) bool {
		return utf8.RuneCountInString(words[i]) > utf8.RuneCountInString(words[j])
	})
	seenWords := make(map[string]bool)
	seenIDs := make(map[string]bool)
	var matches []Program
	searched := 0
	for _, word := range words {
		if seenWords[word] || utf8.RuneCountInString(word) < 3 {
			continue
		}
		seenWords[word] = true
		candidates, err := c.searchTitles(word, year)
		if err != nil && !errors.Is(err, errTooManyResults) {
			return nil, err
		}
		for _, candidate := range candidates {
			if candidate.IMDBID != "" && !seenIDs[candidate.IMDBID] {
				seenIDs[candidate.IMDBID] = true
				matches = append(matches, candidate)
			}
		}
		searched++
		if searched == maxFallbackWords {
			break
		}
	}
	rankTitles(matches, title)
	if len(matches) > maxFallbackResults {
		matches = matches[:maxFallbackResults]
	}
	return matches, nil
}

func titleWords(title string) []string {
	return strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}

func rankTitles(programs []Program, title string) {
	query := []rune(strings.Join(titleWords(title), " "))
	scores := make(map[string]float64, len(programs))
	for _, program := range programs {
		candidate := []rune(strings.Join(titleWords(program.Title), " "))
		length := max(len(query), len(candidate))
		if length > 0 {
			scores[program.IMDBID] = float64(editDistance(query, candidate)) / float64(length)
		}
	}
	sort.SliceStable(programs, func(i, j int) bool {
		return scores[programs[i].IMDBID] < scores[programs[j].IMDBID]
	})
}

// editDistance counts insertions, deletions, and substitutions of Unicode
// characters, using one row of storage for the Levenshtein calculation.
func editDistance(a, b []rune) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i, r := range a {
		diagonal := row[0]
		row[0] = i + 1
		for j, s := range b {
			previous := row[j+1]
			cost := 0
			if r != s {
				cost = 1
			}
			row[j+1] = min(row[j+1]+1, row[j]+1, diagonal+cost)
			diagonal = previous
		}
	}
	return row[len(b)]
}
