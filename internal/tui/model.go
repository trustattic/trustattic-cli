package tui

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
	"gopkg.in/yaml.v3"
)

const (
	// pageSize is the rows asked for when more load; a refresh asks for as many as are loaded.
	pageSize = 100
	// maxRows is the most rows one screen loads, the API's largest page.
	maxRows = 1000
	// nearEnd is how close to the last row the cursor loads more.
	nearEnd      = 5
	baseInterval = 5 * time.Second
	maxInterval  = 60 * time.Second
)

type mode int

const (
	modeList mode = iota
	// modeText shows details, YAML or help in the viewport.
	modeText
)

type tickMsg struct{}

type headerMsg struct {
	account     string
	permissions string
}

type savedMsg struct{ err error }

type pageMsg struct {
	gen  int
	more bool
	page Page
	err  error
	at   time.Time
}

// screen is the state of the table on show.
type screen struct {
	view     View
	rows     []Row
	total    int
	loaded   bool
	err      error
	failures int
	fetching bool
	// lastAttempt is when the last request was sent or answered; the next refresh counts from it.
	lastAttempt time.Time
	loadedAt    time.Time
	cursor      int
	offset      int
	text        string
	filters     map[string]string
	// scope is the API filters the screen was opened with; Esc does not clear them.
	scope map[string]string
	// sortCol is the column sorted by, -1 for the API's own order.
	sortCol int
	desc    bool
}

// entry is a screen to go back to, and the project it was in.
type entry struct {
	screen  screen
	project string
}

// Model is the app: the header, the screen on show and the prompt.
type Model struct {
	api     client.ClientWithResponsesInterface
	project string
	views   []View

	account     string
	permissions string

	screen screen
	// back is the screens Enter came down from, the last one first to go back to.
	back []entry
	// gen changes when the request in flight no longer answers what is on screen.
	gen int

	mode      mode
	textTitle string
	viewport  viewport.Model

	// promptKind is ':' or '/' while the prompt is open, else 0.
	promptKind rune
	input      textinput.Model
	message    string

	width, height int
}

// New builds the app; the first view is where it starts, project is the slug of the current project or empty.
func New(api client.ClientWithResponsesInterface, project string, views ...View) *Model {
	input := textinput.New()
	styles := input.Styles()
	styles.Cursor.Blink = false
	input.SetStyles(styles)
	text := viewport.New()
	text.SoftWrap = true
	return &Model{
		api:      api,
		project:  project,
		views:    views,
		account:  "…",
		screen:   screen{view: views[0], sortCol: -1},
		viewport: text,
		input:    input,
	}
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.loadHeader(), m.fetch(false), tick())
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

// interval is the time between refreshes: 5 seconds, doubled for each failure in a row, 60 at most.
func (m *Model) interval() time.Duration {
	return min(baseInterval<<min(m.screen.failures, 6), maxInterval)
}

func (m *Model) loadHeader() tea.Cmd {
	api, project := m.api, m.project
	return func() tea.Msg {
		ctx := context.Background()
		person, err := action.OwnAccount(ctx, api)
		if err != nil {
			return headerMsg{account: "unknown account", permissions: "unknown"}
		}
		msg := headerMsg{account: cmp.Or(person.Account.Email, person.Account.Name)}
		if project == "" {
			return msg
		}
		resp, err := api.ProjectSlugGetWithResponse(ctx, project, &client.ProjectSlugGetParams{})
		if err != nil || resp.JSON200 == nil {
			msg.permissions = "unknown"
			return msg
		}
		var granted []string
		for _, scope := range person.PermissionsScope {
			if scope.ProjectId == resp.JSON200.Id {
				granted = append(granted, scope.Permissions...)
			}
		}
		msg.permissions = cmp.Or(strings.Join(granted, ","), "none")
		return msg
	}
}

// fetch asks the API for the first page again, as many rows as are loaded, or for the next page when more is set.
func (m *Model) fetch(more bool) tea.Cmd {
	s := &m.screen
	s.fetching = true
	s.lastAttempt = time.Now()

	// A whole number of pages, so the next page starts where the rows end.
	q := Query{Project: m.project, Page: 1, PerPage: min(max((len(s.rows)+pageSize-1)/pageSize, 1)*pageSize, maxRows), Desc: s.desc}
	if more {
		q.Page, q.PerPage = len(s.rows)/pageSize+1, pageSize
	}
	if s.sortCol >= 0 {
		q.OrderField = s.view.Columns[s.sortCol].Key
	}
	if len(s.scope)+len(s.filters) > 0 {
		q.Filters = map[string]string{}
		maps.Copy(q.Filters, s.scope)
		maps.Copy(q.Filters, s.filters)
	}
	load, gen := s.view.Fetch, m.gen
	return func() tea.Msg {
		page, err := load(context.Background(), q)
		return pageMsg{gen: gen, more: more, page: page, err: err, at: time.Now()}
	}
}

// reload starts again from the first page, after the sort or the API filters changed.
func (m *Model) reload() tea.Cmd {
	m.gen++
	m.screen.cursor, m.screen.offset = 0, 0
	if m.screen.fetching {
		return nil
	}
	return m.fetch(false)
}

// visible is the loaded rows that the text filter lets through.
func (m *Model) visible() []Row {
	s := &m.screen
	if s.text == "" {
		return s.rows
	}
	needle := strings.ToLower(s.text)
	return slices.DeleteFunc(slices.Clone(s.rows), func(r Row) bool {
		for _, c := range s.view.Columns {
			if strings.Contains(strings.ToLower(text(lookup(r, c.Key))), needle) {
				return false
			}
		}
		return true
	})
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.viewport.SetWidth(msg.Width)
		m.viewport.SetHeight(max(1, msg.Height-3))
		m.input.SetWidth(max(1, msg.Width-3))
	case headerMsg:
		m.account, m.permissions = msg.account, msg.permissions
	case tickMsg:
		cmd = tick()
		if !m.screen.fetching && m.promptKind == 0 && time.Since(m.screen.lastAttempt) >= m.interval() {
			cmd = tea.Batch(cmd, m.fetch(false))
		}
	case savedMsg:
		if msg.err != nil {
			m.message = "could not remember the project: " + msg.err.Error()
		}
	case pageMsg:
		cmd = m.onPage(msg)
	case tea.KeyPressMsg:
		cmd = m.onKey(msg)
	}

	// Keep the cursor on a row and the rows around it on screen.
	s := &m.screen
	s.cursor = max(0, min(s.cursor, len(m.visible())-1))
	window := max(1, m.height-4)
	s.offset = min(s.offset, s.cursor)
	if s.cursor >= s.offset+window {
		s.offset = s.cursor - window + 1
	}
	return m, cmd
}

func (m *Model) onPage(msg pageMsg) tea.Cmd {
	s := &m.screen
	s.fetching = false
	s.lastAttempt = msg.at
	if msg.gen != m.gen {
		return m.fetch(false)
	}
	if msg.err != nil {
		s.err = msg.err
		s.failures++
		return nil
	}
	s.err, s.failures, s.loaded, s.loadedAt, s.total = nil, 0, true, msg.at, msg.page.Total
	if msg.more {
		s.rows = append(s.rows, msg.page.Rows...)
		return nil
	}

	var selected any
	if rows := m.visible(); s.cursor < len(rows) {
		selected = lookup(rows[s.cursor], cmp.Or(s.view.ID, "id"))
	}
	s.rows = msg.page.Rows
	if selected != nil {
		s.cursor = max(0, slices.IndexFunc(m.visible(), func(r Row) bool { return lookup(r, cmp.Or(s.view.ID, "id")) == selected }))
	}
	return nil
}

func (m *Model) onKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" {
		return tea.Quit
	}
	m.message = ""
	s := &m.screen

	if m.promptKind != 0 {
		return m.onPromptKey(msg)
	}
	if m.mode == modeText {
		if key == "esc" {
			m.mode = modeList
			return nil
		}
		m.viewport, _ = m.viewport.Update(msg)
		return nil
	}

	rows := m.visible()
	switch key {
	case ":", "/":
		m.promptKind = rune(key[0])
		m.input.Prompt = key
		m.input.SetValue("")
		return m.input.Focus()
	case "esc":
		switch {
		case len(s.filters) > 0:
			s.text, s.filters = "", nil
			return m.reload()
		case s.text != "":
			s.text = ""
		case len(m.back) > 0:
			return m.goBack()
		}
	case "enter", "d":
		if s.cursor >= len(rows) {
			break
		}
		if key == "enter" && s.view.Open != nil {
			return m.open(rows[s.cursor])
		}
		var explain map[string]string
		if s.view.Explain != nil {
			explain = s.view.Explain(rows[s.cursor])
		}
		m.showText("Details", details(rows[s.cursor], explain))
	case "y":
		if s.cursor < len(rows) {
			out, err := yaml.Marshal(rows[s.cursor])
			if err != nil {
				m.message = "YAML failed: " + err.Error()
				return nil
			}
			lines := strings.Split(string(out), "\n")
			for i := range lines {
				lines[i] = clean(lines[i])
			}
			m.showText("YAML", strings.Join(lines, "\n"))
		}
	case "?":
		m.showText("Keys", help)
	case "s":
		s.sortCol++
		for s.sortCol < len(s.view.Columns) && s.view.Columns[s.sortCol].NoSort {
			s.sortCol++
		}
		if s.sortCol == len(s.view.Columns) {
			s.sortCol, s.desc = -1, false
		}
		return m.reload()
	case "S":
		if s.sortCol >= 0 {
			s.desc = !s.desc
			return m.reload()
		}
	case "up", "k":
		s.cursor--
	case "down", "j":
		s.cursor++
		return m.loadMoreNearTheEnd()
	case "pgup":
		s.cursor -= max(1, m.height-4)
	case "pgdown":
		s.cursor += max(1, m.height-4)
		return m.loadMoreNearTheEnd()
	case "home", "g":
		s.cursor = 0
	case "end", "G":
		s.cursor = len(rows) - 1
		return m.loadMoreNearTheEnd()
	}
	return nil
}

func (m *Model) showText(title, content string) {
	m.mode, m.textTitle = modeText, title
	m.viewport.SetContent(content)
	m.viewport.GotoTop()
}

func (m *Model) loadMoreNearTheEnd() tea.Cmd {
	s := &m.screen
	if s.fetching || s.err != nil || len(s.rows) >= s.total || len(s.rows) >= maxRows || s.cursor < len(m.visible())-nearEnd {
		return nil
	}
	return m.fetch(true)
}

func (m *Model) onPromptKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.promptKind = 0
		return nil
	case "enter":
		kind, value := m.promptKind, strings.TrimSpace(m.input.Value())
		m.promptKind = 0
		m.input.Blur()
		if kind == ':' {
			return m.goTo(value)
		}
		return m.filter(value)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

func (m *Model) goTo(name string) tea.Cmd {
	if name == "q" || name == "quit" {
		return tea.Quit
	}
	i := slices.IndexFunc(m.views, func(v View) bool { return v.Name == name })
	if i < 0 {
		known := make([]string, len(m.views))
		for i, v := range m.views {
			known[i] = v.Name
		}
		m.message = fmt.Sprintf("unknown screen %q; screens: %s", name, strings.Join(known, ", "))
		return nil
	}
	if m.views[i].Name == m.screen.view.Name && len(m.screen.scope) == 0 {
		return nil
	}
	m.back = nil
	m.screen = screen{view: m.views[i], sortCol: -1}
	m.gen++
	return m.fetch(false)
}

// open goes down to what Enter opens on the row, and keeps the screen it left to go back to.
func (m *Model) open(r Row) tea.Cmd {
	target := m.screen.view.Open(r)
	m.back = append(m.back, entry{m.screen, m.project})
	var project tea.Cmd
	if target.Project != "" {
		project = m.switchProject(target.Project)
	}
	m.screen = screen{view: m.views[slices.IndexFunc(m.views, func(v View) bool { return v.Name == target.Screen })], sortCol: -1, scope: target.Scope}
	m.gen++
	return tea.Batch(project, m.fetch(false))
}

// goBack returns to the screen Enter came down from, and to its project.
func (m *Model) goBack() tea.Cmd {
	last := m.back[len(m.back)-1]
	m.back = m.back[:len(m.back)-1]
	var project tea.Cmd
	if last.project != m.project {
		project = m.switchProject(last.project)
	}
	m.screen = last.screen
	m.gen++
	return tea.Batch(project, m.fetch(false))
}

// switchProject makes the project current and reloads the header. A project is remembered, so the next start opens on it.
func (m *Model) switchProject(slug string) tea.Cmd {
	m.project = slug
	if slug == "" {
		return m.loadHeader()
	}
	return tea.Batch(m.loadHeader(), func() tea.Msg {
		cfg, err := cli.LoadConfig()
		if err == nil {
			cfg.CurrentProject = slug
			err = cli.SaveConfig(cfg)
		}
		return savedMsg{err}
	})
}

// filter applies what `/` was given: text for the loaded rows, key=value for the API, nothing to clear both.
func (m *Model) filter(value string) tea.Cmd {
	s := &m.screen
	key, val, isAPI := strings.Cut(value, "=")
	if !isAPI {
		hadAPI := len(s.filters) > 0
		s.text = value
		if value == "" {
			s.filters = nil
		}
		if value == "" && hadAPI {
			return m.reload()
		}
		return nil
	}

	key, val = strings.TrimSpace(key), strings.TrimSpace(val)
	if !slices.Contains(s.view.Filters, key) {
		if len(s.view.Filters) == 0 {
			m.message = fmt.Sprintf("unknown filter %q: this screen has no API filters", key)
		} else {
			m.message = fmt.Sprintf("unknown filter %q; filters: %s", key, strings.Join(s.view.Filters, ", "))
		}
		return nil
	}
	if s.filters == nil {
		s.filters = map[string]string{}
	}
	if val == "" {
		delete(s.filters, key)
	} else {
		s.filters[key] = val
	}
	return m.reload()
}

func (m *Model) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	return v
}
