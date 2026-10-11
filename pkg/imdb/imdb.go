// Package imdb provides a small client for the OMDB API used to search for
// movies and shows and to fetch their details and episodes.
package imdb

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"
)

// DefaultBaseURL is the OMDB API endpoint.
const DefaultBaseURL = "https://www.omdbapi.com/"

// Program describes a movie, show or episode as returned by OMDB.
type Program struct {
	Title    string `json:"Title"`
	Year     string `json:"Year"`
	IMDBID   string `json:"imdbID"`
	Type     string `json:"Type"`
	Seasons  string `json:"totalSeasons"`
	Length   string `json:"Runtime"`
	Episode  string `json:"Episode"`
	Rating   string `json:"imdbRating"`
	Released string `json:"Released"`
	Genre    string `json:"Genre"`
	Director string `json:"Director"`
	Actors   string `json:"Actors"`
	Plot     string `json:"Plot"`
	Awards   string `json:"Awards"`
}

// EpisodeResponse is the OMDB response for a season's episode listing.
type EpisodeResponse struct {
	Title    string    `json:"Title"`
	Season   string    `json:"Season"`
	Episodes []Program `json:"Episodes"`
	Response string    `json:"Response"`
}

// Client talks to the OMDB API. The zero value is not usable; use NewClient.
type Client struct {
	APIKey     string
	BaseURL    string
	HTTPClient *http.Client
}

// NewClient returns a Client for the given OMDB API key using default settings.
func NewClient(apiKey string) *Client {
	return &Client{
		APIKey:     apiKey,
		BaseURL:    DefaultBaseURL,
		HTTPClient: http.DefaultClient,
	}
}

func (c *Client) get(query url.Values, v any) error {
	query.Set("apikey", c.APIKey)
	resp, err := c.HTTPClient.Get(c.BaseURL + "?" + query.Encode())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("OMDB returned HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

// Search returns the IMDB IDs matching the given title and optional year.
func (c *Client) Search(title, year string) ([]string, error) {
	programs, err := c.searchTitles(title, year)
	if err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(programs))
	for _, item := range programs {
		ids = append(ids, item.IMDBID)
	}
	return ids, nil
}

// ProgramInfo fetches the full details for a single IMDB ID.
func (c *Client) ProgramInfo(imdbID string) (Program, error) {
	var info Program
	if err := c.get(url.Values{"i": {imdbID}, "plot": {"full"}}, &info); err != nil {
		return Program{}, err
	}
	return info, nil
}

// Episodes returns the episodes of a season for the given series IMDB ID.
func (c *Client) Episodes(imdbID, season string) ([]Program, error) {
	var resp EpisodeResponse
	if err := c.get(url.Values{"i": {imdbID}, "Season": {season}}, &resp); err != nil {
		return nil, err
	}
	return resp.Episodes, nil
}

// SearchWithDetails searches for a title, falling back to similar titles when
// there are no matches, and concurrently fetches their full details.
func (c *Client) SearchWithDetails(title, year string) ([]Program, error) {
	result, err := c.SearchWithFallback(title, year)
	return result.Programs, err
}

func (c *Client) fetchProgramDetails(matches []Program) ([]Program, error) {
	programs := make([]Program, len(matches))
	errs := make([]error, len(matches))
	var wg sync.WaitGroup
	for i, match := range matches {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			programs[i], errs[i] = c.ProgramInfo(id)
		}(i, match.IMDBID)
	}
	wg.Wait()

	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return programs, nil
}
