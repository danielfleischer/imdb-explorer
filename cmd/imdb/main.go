package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/danielfleischer/imdb-explorer/pkg/imdb"
)

var Version = "dev"

// detailWidth is the render width of the details viewport.
const detailWidth = 100

var (
	titleColor  = color.New(color.FgCyan).SprintFunc()
	yearColor   = color.New(color.FgGreen).SprintFunc()
	ratingColor = color.New(color.FgHiBlue).SprintFunc()
	infoColor   = color.New(color.FgYellow).SprintFunc()
	hintColor   = color.New(color.FgHiBlack, color.Bold).SprintFunc()
)

// state enumerates the screens the TUI can be in.
type state int

const (
	stateLoading         state = iota // fetching search results
	stateList                         // main results table
	stateNewQuery                     // entering a new query
	stateEpisodeOptions               // "Find Episode" / "Browse" for a series
	stateSeasonSelection              // choosing a season
	stateEpisodeDisplay               // episode list for a season
)

func newSearchCmd(client *imdb.Client, query, year string) tea.Cmd {
	return func() tea.Msg {
		result, err := client.SearchWithFallback(query, year)
		if err != nil {
			return searchResultsMsg{err: err}
		}
		return searchResultsMsg{programs: result.Programs, similar: result.Similar}
	}
}

type detailsMsg struct {
	details imdb.Program
	err     error
	imdbID  string
}
type searchResultsMsg struct {
	programs []imdb.Program
	similar  bool
	err      error
}

type model struct {
	client          *imdb.Client
	table           table.Model
	state           state
	selectedProgram imdb.Program
	programs        []imdb.Program
	episodeRows     []imdb.Program
	infoViewport    viewport.Model
	showDetails     bool
	programCache    map[string]imdb.Program
	newQueryInput   textinput.Model
	spinner         spinner.Model
	query           string
	year            string
	searchSimilar   bool
	searchErr       error
}

func (m model) Init() tea.Cmd {
	return tea.Batch(newSearchCmd(m.client, m.query, m.year), m.spinner.Tick)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "ctrl+c" {
		return m, tea.Quit
	}
	switch msg := msg.(type) {
	case searchResultsMsg:
		m.searchErr = msg.err
		m.searchSimilar = msg.similar
		m.programs = msg.programs
		m.table = builtShowsTable(msg.programs)
		m.state = stateList
		for _, program := range msg.programs {
			m.programCache[program.IMDBID] = program
		}
		return maybeUpdateDetails(m)
	case detailsMsg:
		m.programCache[msg.imdbID] = msg.details
		setDetails(&m.infoViewport, msg.details)
		return m, nil
	}
	if m.state == stateNewQuery {
		var cmd tea.Cmd
		m.newQueryInput, cmd = m.newQueryInput.Update(msg)
		if keyMsg, ok := msg.(tea.KeyMsg); ok && keyMsg.String() == "enter" {
			query := m.newQueryInput.Value()
			m.query = query
			m.state = stateLoading
			s := spinner.New()
			s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("36"))
			m.spinner = s
			return m, tea.Batch(newSearchCmd(m.client, query, m.year), m.spinner.Tick)
		}
		return m, cmd
	}
	if m.state == stateLoading {
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, tea.Batch(cmd, m.spinner.Tick)
	}
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if len(m.table.Rows()) == 0 {
			switch msg.String() {
			case "enter", "tab", "r", "up", "ctrl+p", "p", "down", "ctrl+n", "n":
				return m, nil
			}
		}
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "up", "ctrl+p", "p":
			m.table.MoveUp(1)
			return maybeUpdateDetails(m)
		case "down", "ctrl+n", "n":
			m.table.MoveDown(1)
			return maybeUpdateDetails(m)
		case "tab":
			m.showDetails = !m.showDetails
			if m.showDetails && (m.state == stateList || m.state == stateEpisodeDisplay) {
				var imdbID string
				if m.state == stateList {
					imdbID = m.programs[m.table.Cursor()].IMDBID
				} else {
					imdbID = m.episodeRows[m.table.Cursor()].IMDBID
				}
				vp := viewport.New(detailWidth, 10)
				vp.SetContent("")
				m.infoViewport = vp
				if program, ok := m.programCache[imdbID]; ok {
					setDetails(&m.infoViewport, program)
					return m, nil
				}
				return m, fetchDetailsCmd(m.client, imdbID)
			}
		case "s":
			ti := textinput.New()
			ti.Placeholder = "Enter new query"
			ti.Focus()
			ti.CharLimit = 156
			m.newQueryInput = ti
			m.episodeRows = nil
			m.state = stateNewQuery
			return m, nil
		case "r":
			var id string
			switch m.state {
			case stateList:
				id = m.programs[m.table.Cursor()].IMDBID
			case stateEpisodeDisplay:
				id = m.episodeRows[m.table.Cursor()].IMDBID
			}
			if id != "" {
				openBrowser(fmt.Sprintf("https://www.imdb.com/title/%s/reviews", id))
				return m, tea.Quit
			}
		case "b":
			switch m.state {
			case stateEpisodeDisplay:
				// Go back one level: from episode list to season selection.
				return builtSeasonSelection(m)
			case stateSeasonSelection, stateEpisodeOptions:
				// Go back one level: to the main results table.
				m.table = builtShowsTable(m.programs)
				m.state = stateList
				if m.showDetails && len(m.programs) > 0 {
					imdbID := m.programs[m.table.Cursor()].IMDBID
					if program, ok := m.programCache[imdbID]; ok {
						setDetails(&m.infoViewport, program)
						return m, nil
					}
					return m, fetchDetailsCmd(m.client, imdbID)
				}
				return m, nil
			default:
				return m, nil
			}
		case "enter":
			if m.state == stateList {
				movie := m.programs[m.table.Cursor()]
				if movie.Type == "series" {
					m.selectedProgram = movie
					columns := []table.Column{
						{Title: "Options", Width: 20},
					}
					optionsRows := []table.Row{
						{"Find Episode"},
						{"Browse"},
					}
					m.table = table.New(
						table.WithColumns(columns),
						table.WithRows(optionsRows),
						table.WithFocused(true),
					)
					m.table.SetHeight(len(optionsRows) + 2)
					m.state = stateEpisodeOptions
					return m, nil
				} else {
					openBrowser(fmt.Sprintf("https://www.imdb.com/title/%s", movie.IMDBID))
					return m, tea.Quit
				}
			} else if m.state == stateEpisodeOptions {
				selectedOption := m.table.SelectedRow()[0]
				if selectedOption == "Browse" {
					openBrowser(fmt.Sprintf("https://www.imdb.com/title/%s", m.selectedProgram.IMDBID))
					return m, tea.Quit
				} else if selectedOption == "Find Episode" {
					return builtSeasonSelection(m)
				}
			} else if m.state == stateSeasonSelection {
				selectedSeason := m.table.SelectedRow()[0]
				episodes, err := m.client.Episodes(m.selectedProgram.IMDBID, selectedSeason)
				if err != nil {
					fmt.Println("Error fetching episodes:", err)
					return m, tea.Quit
				}
				maxTitleLength := 0
				for _, episode := range episodes {
					if len(episode.Title) > maxTitleLength {
						maxTitleLength = len(episode.Title)
					}
				}
				columns := []table.Column{
					{Title: "Episode", Width: 10},
					{Title: "Title", Width: maxTitleLength + 10},
					{Title: "Rating", Width: 12},
					{Title: "Released", Width: 20},
					{Title: "Link", Width: 0},
				}
				var tableRows []table.Row
				var episodeRows []imdb.Program
				for _, ep := range episodes {
					episodeRows = append(episodeRows, ep)
					tableRows = append(tableRows, table.Row{
						ep.Episode,
						titleColor(ep.Title),
						ratingColor(ep.Rating),
						yearColor(ep.Released),
						fmt.Sprintf("https://www.imdb.com/title/%s", ep.IMDBID),
					})
				}
				m.table = table.New(
					table.WithColumns(columns),
					table.WithRows(tableRows),
					table.WithFocused(true),
				)
				m.table.SetHeight(len(tableRows) + 2)
				m.episodeRows = episodeRows
				m.state = stateEpisodeDisplay
				if m.showDetails && len(m.episodeRows) > 0 {
					return m, fetchDetailsCmd(m.client, m.episodeRows[m.table.Cursor()].IMDBID)
				}
				return m, nil
			} else if m.state == stateEpisodeDisplay {
				imdbID := m.episodeRows[m.table.Cursor()].IMDBID
				openBrowser(fmt.Sprintf("https://www.imdb.com/title/%s", imdbID))
				return m, tea.Quit
			}
			return m, nil
		}
	}
	return m, nil
}

func (m model) View() string {
	if m.state == stateNewQuery {
		return m.newQueryInput.View() + "\n\nPress enter to search."
	}
	if m.state == stateLoading {
		return "Searching... " + m.spinner.View()
	}
	view := ""
	if m.state == stateList {
		switch {
		case m.searchErr != nil:
			view = fmt.Sprintf("Search failed: %v\n\n", m.searchErr)
		case len(m.programs) == 0:
			view = fmt.Sprintf("No titles found for %q. Press s to try another query.\n\n", m.query)
		case m.searchSimilar:
			view = fmt.Sprintf("See also: titles similar to %q\n\n", m.query)
		}
	}
	view += m.table.View() + hintColor("\n\nRET: browse | r: reviews | TAB: toggle details | up/down/n/p: move | b: back | s: new query | q: quit")
	if m.showDetails && len(m.table.Rows()) > 0 {
		view += infoColor("\n================ DETAILS =================\n\n")
		view += infoColor(m.infoViewport.View() + "\n")
		view += infoColor("=========================================\n")
	}
	return view
}

func main() {
	var year string

	var rootCmd = &cobra.Command{
		Use:     "imdb [movie/show title]",
		Short:   "CLI app to search movies or shows on IMDB",
		Args:    cobra.MinimumNArgs(1),
		Version: Version,
		Run: func(cmd *cobra.Command, args []string) {
			title := strings.Join(args, " ")
			apiKey := os.Getenv("OMDB_API_KEY")
			if apiKey == "" {
				fmt.Println("Error: OMDB_API_KEY environment variable is not set.")
				return
			}

			s := spinner.New()
			s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("36"))

			m := model{
				client:       imdb.NewClient(apiKey),
				table:        builtShowsTable([]imdb.Program{}),
				programs:     []imdb.Program{},
				programCache: make(map[string]imdb.Program),
				query:        title,
				year:         year,
				state:        stateLoading,
				spinner:      s,
			}

			p := tea.NewProgram(m)
			if _, err := p.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v", err)
				os.Exit(1)
			}
		},
	}

	rootCmd.Flags().StringVarP(&year, "year", "y", "", "Year of release")

	rootCmd.Execute()
}

func builtSeasonSelection(m model) (model, tea.Cmd) {
	count, err := strconv.Atoi(m.selectedProgram.Seasons)
	if err != nil {
		fmt.Println("Invalid seasons count:", m.selectedProgram.Seasons)
		return m, tea.Quit
	}
	columns := []table.Column{
		{Title: "Select Season", Width: 16},
	}
	var seasonRows []table.Row
	for i := 1; i <= count; i++ {
		seasonRows = append(seasonRows, table.Row{fmt.Sprintf("%d", i)})
	}
	m.table = table.New(
		table.WithColumns(columns),
		table.WithRows(seasonRows),
		table.WithFocused(true),
	)
	m.table.SetHeight(len(seasonRows) + 2)
	m.state = stateSeasonSelection
	if m.showDetails {
		return m, fetchDetailsCmd(m.client, m.selectedProgram.IMDBID)
	}
	return m, nil
}

func builtShowsTable(programs []imdb.Program) table.Model {
	maxTitleLength := 0
	for _, movie := range programs {
		if len(movie.Title) > maxTitleLength {
			maxTitleLength = len(movie.Title)
		}
	}

	columns := []table.Column{
		{Title: "Title", Width: maxTitleLength + 10},
		{Title: "Year", Width: 16},
		{Title: "Rating", Width: 12},
		{Title: "Type", Width: 10},
		{Title: "Length", Width: 10},
		{Title: "Seasons", Width: 10},
		{Title: "Link", Width: 0},
	}

	var rows []table.Row
	for _, item := range programs {
		rows = append(rows, table.Row{
			titleColor(item.Title),
			yearColor(item.Year),
			ratingColor(item.Rating),
			cases.Title(language.English).String(item.Type),
			item.Length,
			item.Seasons,
			fmt.Sprintf("https://www.imdb.com/title/%s", item.IMDBID),
		})
	}

	t := table.New(
		table.WithColumns(columns),
		table.WithRows(rows),
		table.WithFocused(true),
	)
	t.SetHeight(len(rows) + 2)
	return t
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", url)
	default:
		fmt.Println("Unsupported OS:", runtime.GOOS)
		os.Exit(1)
	}
	if err := cmd.Start(); err != nil {
		fmt.Println("Error opening browser:", err)
	}
}

func maybeUpdateDetails(m model) (model, tea.Cmd) {
	if m.showDetails && len(m.table.Rows()) > 0 && (m.state == stateList || m.state == stateEpisodeDisplay) {
		var imdbID string
		if m.state == stateList {
			imdbID = m.programs[m.table.Cursor()].IMDBID
		} else {
			imdbID = m.episodeRows[m.table.Cursor()].IMDBID
		}
		if program, ok := m.programCache[imdbID]; ok {
			setDetails(&m.infoViewport, program)
			return m, nil
		}
		return m, fetchDetailsCmd(m.client, imdbID)
	}
	return m, nil
}

func fetchDetailsCmd(client *imdb.Client, imdbID string) tea.Cmd {
	return func() tea.Msg {
		program, err := client.ProgramInfo(imdbID)
		return detailsMsg{details: program, err: err, imdbID: imdbID}
	}
}

func buildDetails(program imdb.Program) string {
	details := fmt.Sprintf(
		"Title: %s\nYear: %s\nRated: %s\nGenre: %s\nDirector: %s\nActors: %s\nPlot: %s\nAwards: %s",
		program.Title,
		program.Year,
		program.Rating,
		program.Genre,
		program.Director,
		program.Actors,
		program.Plot,
		program.Awards,
	)
	// Wrap long lines (e.g. Plot) to the viewport width so they don't get truncated.
	return lipgloss.NewStyle().Width(detailWidth).Render(details)
}

// setDetails renders the program details into the viewport and grows the
// viewport height to fit the (wrapped) content so nothing is cut off.
func setDetails(vp *viewport.Model, program imdb.Program) {
	content := buildDetails(program)
	vp.SetContent(content)
	vp.Height = lipgloss.Height(content)
}
