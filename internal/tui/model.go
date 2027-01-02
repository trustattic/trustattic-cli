package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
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
	// project is the project the answer is about; an answer for another one is late.
	project     string
	account     string
	permissions string
	granted     []string
	service     bool
	projects    []project
	numbers     []string
	// err is why the project numbers could not be read or saved.
	err error
}

// stage is what a pending action waits for.
type stage int

const (
	// stageAsk waits for yes, no or advanced.
	stageAsk stage = iota
	// stageName waits for the name typed out.
	stageName
	// stageFields waits for the advanced fields typed out.
	stageFields
	// stageCount waits for the number of rows typed out.
	stageCount
)

// pending is an action that waits for the person's answer.
type pending struct {
	act   RowAction
	row   Row
	stage stage
	// note is what happened before, shown above the question.
	note string
	// answers are the answers of the form of the action.
	answers []string
	// bulk is the rows of an action on several rows, each with the action that fits it.
	bulk []bulkRow
	// closeText closes the text view the question is about once it is answered.
	closeText bool
}

// nextStep is what the message line offers after something was done: v opens it.
type nextStep struct {
	// message says what was done; label says what v opens.
	message, label string
	open           func(m *Model) tea.Cmd
}

// actionMsg is the end of an action: its report, or the error.
type actionMsg struct {
	project string
	// view is the screen the action was started on.
	view   string
	act    RowAction
	row    Row
	report string
	err    error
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
	note     string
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
	// from is the name of the row the screen was opened from.
	from string
	// want is the id of the row the cursor goes to as soon as it is loaded.
	want string
	// named is the filters that were typed as a name, by API filter: what was typed.
	named map[string]string
	// panel is set while the details page of the row under the cursor is on show over the table.
	panel bool
	// one is set for a screen that is the details of one item reached through a link: it holds that row only, and is read when it opens, on Ctrl-R and after an action.
	one *itemRef
	// focus is the link or value of the page that Tab stopped on, counted from 1; 0 for none.
	focus int
	// related is the rows the page of the item shows besides the item, read when the page opens.
	related *related
	// sortCol is the column sorted by, -1 for the API's own order.
	sortCol int
	desc    bool
	// selected is the keys of the rows Space selected.
	selected map[string]bool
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
	projects    []project
	numbers     []string
	permissions string
	// granted is the permissions of the person in the project; an action that needs another is not offered.
	granted []string
	// service is set when the signed-in account is a service account.
	service bool
	// pending is the action that waits for the person's answer.
	pending *pending
	// form is the form that is open.
	form *formState
	// formGen counts the forms opened, so a late answer finds its form closed.
	formGen int
	// editing is the document that is open in the editor.
	editing *editState

	// kept is the lists of the open project that names are joined from, by kind.
	kept map[string]*kept
	// unknown is when each id a row names and the kept list lacked was first seen, by kind and id.
	unknown map[string]time.Time
	// gone is the ids that a list read after they appeared still lacked, by kind and id.
	gone map[string]bool

	screen screen
	// back is the screens Enter came down from, the last one first to go back to.
	back []entry
	// gen changes when the request in flight no longer answers what is on screen.
	gen int

	mode      mode
	textTitle string
	// copy is the secret the text view shows once; c copies it.
	copy     string
	viewport viewport.Model

	// promptKind is ':' or '/' while the prompt is open, else 0.
	promptKind rune
	input      textinput.Model
	message    string
	// next is what v opens after an action or a save; it ends when another message comes or the screen is left.
	next *nextStep

	width, height int
	// compact is set when Ctrl-E asked for the one-line header.
	compact bool
	version string
	// newer is a later version that is out, and findNewer looks for it; nil in a test.
	newer     string
	findNewer func(ctx context.Context) string
}

// updateMsg is the newer version that is out; empty when there is none.
type updateMsg string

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
	cmds := []tea.Cmd{m.loadHeader(), m.fetch(false), tick()}
	if find := m.findNewer; find != nil {
		cmds = append(cmds, func() tea.Msg { return updateMsg(find(context.Background())) })
	}
	return tea.Batch(cmds...)
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

// interval is the time between refreshes: 5 seconds, doubled for each failure in a row, 60 at most.
func (m *Model) interval() time.Duration {
	return min(baseInterval<<min(m.screen.failures, 6), maxInterval)
}

func (m *Model) loadHeader() tea.Cmd {
	api, slug := m.api, m.project
	return func() tea.Msg {
		ctx := context.Background()
		person, err := action.OwnAccount(ctx, api)
		if err != nil {
			return headerMsg{project: slug, account: "unknown account", permissions: "unknown"}
		}
		msg := headerMsg{project: slug, account: cmp.Or(person.Account.Email, person.Account.Name), service: person.Account.Type == "SERVICE_ACCOUNT"}

		// The numbers of the projects: the saved ones, kept in step with the projects the account sees, read and written under one lock.
		accountID := person.Account.Id.String()
		var list struct {
			Data []project `json:"data"`
		}
		body, listErr := action.ListAll(ctx, action.ProjectFetch(api))
		if listErr == nil {
			listErr = json.Unmarshal(body, &list)
		}
		err = cli.UpdateConfig(func(c *cli.Config) {
			msg.numbers = c.NumberedProjects[accountID]
			if listErr != nil {
				return
			}
			msg.numbers = keepNumbers(msg.numbers, list.Data)
			if slices.ContainsFunc(list.Data, func(p project) bool { return p.Slug == slug }) {
				msg.numbers = giveNumber(msg.numbers, slug)
			}
			if c.NumberedProjects == nil {
				c.NumberedProjects = map[string][]string{}
			}
			c.NumberedProjects[accountID] = msg.numbers
		})
		switch {
		case err != nil:
			msg.err = fmt.Errorf("project numbers not kept: %w", err)
		case listErr != nil:
			msg.err = fmt.Errorf("projects not read: %w", listErr)
		default:
			msg.projects = list.Data
		}
		if slug == "" {
			return msg
		}
		resp, err := api.ProjectSlugGetWithResponse(ctx, slug, &client.ProjectSlugGetParams{})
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
		msg.granted = granted
		msg.permissions = cmp.Or(strings.Join(granted, ","), "none")
		return msg
	}
}

// fetch asks the API for the first page again, as many rows as are loaded, or for the next page when more is set.
func (m *Model) fetch(more bool) tea.Cmd {
	s := &m.screen
	s.fetching = true
	s.lastAttempt = time.Now()
	if s.one != nil {
		return m.fetchOne()
	}

	// A whole number of pages, so the next page starts where the rows end.
	q := Query{Project: m.project, Page: 1, PerPage: min(max((len(s.rows)+pageSize-1)/pageSize, 1)*pageSize, maxRows), Desc: s.desc}
	if more {
		q.Page, q.PerPage = len(s.rows)/pageSize+1, pageSize
	}
	if s.sortCol >= 0 {
		q.OrderField = s.view.Columns[s.sortCol].Key
	} else if s.view.Order != "" {
		q.OrderField, q.Desc = s.view.Order, true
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
func (m *Model) visible() []Row { return m.visibleIn(&m.screen) }

// visibleIn is the rows of one screen that the text filter lets through.
func (m *Model) visibleIn(s *screen) []Row {
	if s.text == "" {
		return s.rows
	}
	needle := strings.ToLower(s.text)
	return slices.DeleteFunc(slices.Clone(s.rows), func(r Row) bool {
		for _, c := range s.view.Columns {
			if strings.Contains(strings.ToLower(m.cell(r, c)+" "+text(lookup(r, c.Key))), needle) {
				return false
			}
		}
		return true
	})
}

// rowsShown is how many rows the table has room for: its lines less the column titles.
func (m *Model) rowsShown() int { return max(1, m.layout().body-1-len(m.noteLines())) }

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(max(1, msg.Width-8))
	case updateMsg:
		if m.newer = string(msg); m.newer != "" && m.message == "" {
			// The command that updates is too long for the footer; it is printed after the app ends.
			m.message = "trustattic " + clean(m.newer) + " is available. Quit to see how to update"
		}
	case headerMsg:
		if msg.project == m.project {
			m.account, m.permissions, m.granted, m.service = msg.account, msg.permissions, msg.granted, msg.service
			if msg.numbers != nil {
				m.numbers = msg.numbers
			}
			if msg.projects != nil {
				m.projects = msg.projects
			}
			if msg.err != nil {
				m.message = clean(msg.err.Error())
			}
		}
	case tickMsg:
		cmd = tick()
		row, _ := m.pageRow()
		if !m.screen.fetching && (m.screen.one == nil || waits(row)) && m.promptKind == 0 && m.pending == nil && m.form == nil && time.Since(m.screen.lastAttempt) >= m.interval() {
			cmd = tea.Batch(cmd, m.fetch(false))
		}
	case savedMsg:
		if msg.err != nil {
			m.message = "could not remember the project: " + msg.err.Error()
		}
	case pageMsg:
		cmd = m.onPage(msg)
		if msg.err == nil && msg.gen == m.gen {
			m.noteUnknown()
			cmd = tea.Batch(cmd, m.readLists(), m.seek(), m.readRelated())
		}
	case namesMsg:
		m.onNames(msg)
	case relatedMsg:
		m.onRelated(msg)
	case actionMsg:
		cmd = m.onAction(msg)
		if m.screen.one != nil && !m.screen.fetching {
			m.screen.related = nil
			cmd = tea.Batch(cmd, m.fetch(false))
		}
	case formLoadedMsg:
		cmd = m.onFormLoaded(msg)
	case aboutMsg:
		m.onAbout(msg)
	case submitMsg:
		cmd = m.onSubmit(msg)
	case linkMsg:
		if msg.err != nil {
			m.message = "could not open the browser, ctrl+y copies the link: " + msg.err.Error()
		}
	case editReadMsg:
		cmd = m.onEditRead(msg)
	case editorDoneMsg:
		m.onEditorDone(msg)
	case bulkMsg:
		m.onBulk(msg)
	case tea.KeyPressMsg:
		cmd = m.onKey(msg)
	case tea.PasteMsg:
		if m.form != nil {
			cmd = m.toPage(msg)
		} else if m.promptKind != 0 || m.pending != nil {
			m.input, cmd = m.input.Update(msg)
		}
	default:
		// The questions of a form talk to themselves.
		cmd = m.toPage(msg)
	}
	m.sizeForm()

	// Another message takes the place of the offer.
	if m.message != "" {
		m.next = nil
	}

	// Keep the cursor on a row and the rows around it on screen.
	s := &m.screen
	s.cursor = max(0, min(s.cursor, len(m.visible())-1))
	m.viewport.SetWidth(max(1, m.width-2))
	m.viewport.SetHeight(max(1, m.layout().body-len(m.textDialog())))
	if s.panel && s.loaded && m.mode == modeList {
		lines, _ := m.renderPage(max(1, m.width-2))
		// A bare line is as wide as the screen, and the viewport counts its mark as one more column.
		m.viewport.SetWidth(m.width + 1)
		m.viewport.SetContent(strings.Join(lines, "\n"))
	}
	window := m.rowsShown()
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
	s.err, s.failures, s.loaded, s.loadedAt, s.total, s.note = nil, 0, true, msg.at, msg.page.Total, msg.page.Note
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
		i := slices.IndexFunc(m.visible(), func(r Row) bool { return lookup(r, cmp.Or(s.view.ID, "id")) == selected })
		if i < 0 && s.panel && s.one == nil {
			s.panel, m.message = false, "the item is gone"
		}
		s.cursor = max(0, i)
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

	if m.pending != nil {
		return m.onPendingKey(msg)
	}
	if m.form != nil {
		return m.onFormKey(msg)
	}
	if m.promptKind != 0 {
		return m.onPromptKey(msg)
	}
	// q is Esc where nothing is typed.
	if key == "q" {
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		key = "esc"
	}
	if key == "ctrl+e" {
		m.compact = !m.compact
		return nil
	}
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' && m.copy == "" {
		n := int(key[0] - '0')
		if n > len(m.numbers) || m.numbers[n-1] == "" || m.numbers[n-1] == m.project {
			return nil
		}
		// Stay on the same kind of screen: its parent when it needs a row of one, the connections when it belongs to no project.
		name := s.view.Name
		if s.view.Global {
			name = "home"
		} else if s.view.Parent != "" {
			name = s.view.Parent
		}
		return m.switchTo(m.numbers[n-1], name)
	}
	if m.mode == modeText {
		switch {
		case key == "esc":
			m.mode, m.copy = modeList, ""
		case key == "c" && m.copy != "":
			m.message = "copied to the clipboard"
			return tea.SetClipboard(m.copy)
		case key == "home" || key == "g":
			m.viewport.GotoTop()
		case key == "end" || key == "G":
			m.viewport.GotoBottom()
		default:
			m.viewport, _ = m.viewport.Update(msg)
		}
		return nil
	}

	if s.panel {
		if cmd, ok := m.onPanelKey(msg); ok {
			return cmd
		}
	}
	rows := m.visible()
	if cmd, ok := m.onActionKey(key); ok {
		return cmd
	}
	if cmd, ok := m.onEditKey(key); ok {
		return cmd
	}
	if cmd, ok := m.onOpenKey(key); ok {
		return cmd
	}
	if cmd, ok := m.onLinkKey(key); ok {
		return cmd
	}
	switch key {
	case ":", "/":
		return m.openPrompt(rune(key[0]))
	case "esc":
		switch {
		case len(s.selected) > 0:
			s.selected = nil
		case len(s.filters) > 0:
			s.text, s.filters = "", nil
			return m.reload()
		case s.text != "":
			s.text = ""
		case len(m.back) > 0:
			return m.goBack()
		default:
			m.message = "this is the first screen: :q or ctrl+c quits"
		}
	case "f":
		if len(s.view.Picks) == 0 {
			m.message = "this screen has no filters, / searches its rows"
			return nil
		}
		return m.openFilter()
	case "n":
		if s.view.Name == "home" {
			return m.addFromHome()
		}
		m.message = "nothing can be added here: n adds a connection, a schedule, a member, a project, an account or a token"
	case "enter", "d":
		if s.cursor >= len(rows) {
			break
		}
		// A row that opens nothing shows its details.
		if key == "enter" {
			if target, ok := enterTarget(s.view, rows[s.cursor]); ok {
				return m.open(target)
			}
		}
		if m.hasPage() {
			return m.openPage()
		}
		m.showText("Details", details(rows[s.cursor]))
	case " ", "space":
		if s.cursor < len(rows) {
			id := m.rowKey(rows[s.cursor])
			if s.selected[id] {
				delete(s.selected, id)
			} else {
				if s.selected == nil {
					s.selected = map[string]bool{}
				}
				s.selected[id] = true
			}
			s.cursor++
			return m.loadMoreNearTheEnd()
		}
	case "v":
		if m.next != nil {
			return m.next.open(m)
		}
	case "o":
		if id := m.connectionOf(); id != "" {
			return m.open(Target{Screen: "connections", Select: id})
		}
	case "u":
		if s.view.Use && s.cursor < len(rows) {
			return m.switchProject(text(rows[s.cursor]["slug"]))
		}
	case "ctrl+r":
		m.staleLists()
		s.related = nil
		if s.fetching {
			return m.loadHeader()
		}
		return tea.Batch(m.loadHeader(), m.fetch(false))
	case "y":
		if s.cursor < len(rows) {
			out, err := yaml.Marshal(rows[s.cursor])
			if err != nil {
				m.message = "YAML failed: " + err.Error()
				return nil
			}
			m.showText("YAML", cleanLines(string(out)))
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
		s.cursor -= m.rowsShown()
	case "pgdown":
		s.cursor += m.rowsShown()
		return m.loadMoreNearTheEnd()
	case "home", "g":
		s.cursor = 0
	case "end", "G":
		s.cursor = len(rows) - 1
		return m.loadMoreNearTheEnd()
	}
	return nil
}

// why is what keeps the action from the row; empty when it fits.
func (ra RowAction) why(r Row) string {
	if ra.Unavailable == nil {
		return ""
	}
	return ra.Unavailable(r)
}

// permitted tells whether the person has the permission the action needs.
func (m *Model) permitted(a action.Action) bool {
	return a.Permission == "" || slices.Contains(m.granted, a.Permission)
}

// rowFor is the row an action works on: the one under the cursor, or for a Create action the scope and the filters the screen shows; false when there is none.
func (m *Model) rowFor(ra RowAction) (Row, bool) {
	if ra.Create {
		row := Row{}
		for k, v := range m.screen.scope {
			row[k] = v
		}
		for k, v := range m.screen.filters {
			row[k] = v
		}
		return row, true
	}
	rows := m.visible()
	if m.screen.cursor >= len(rows) {
		return nil, false
	}
	return rows[m.screen.cursor], true
}

// offered tells whether the person has the permission the row action needs.
func (m *Model) offered(ra RowAction) bool { return m.permitted(ra.Action) }

// onActionKey handles a key that an action of the screen is on; ok is false when none is.
func (m *Model) onActionKey(key string) (cmd tea.Cmd, ok bool) {
	// A page acts on its own row, not on the rows selected in the table behind it.
	if rows := m.selectedRows(); len(rows) > 0 && !m.screen.panel {
		if cmd, ok := m.onBulkKey(key, rows); ok {
			return cmd, true
		}
	}
	var why string
	for _, ra := range m.screen.view.Actions {
		if ra.Key != key {
			continue
		}
		row, hasRow := m.rowFor(ra)
		switch {
		case !hasRow:
			return nil, true
		case ra.Changes && cli.ReadOnly():
			why = "read-only mode: nothing can be changed"
		case !m.offered(ra):
			why = "needs permission " + ra.Action.Permission
		default:
			if why = ra.why(row); why == "" {
				return m.ask(ra, row, ""), true
			}
		}
		ok = true
	}
	m.message = why
	return nil, ok
}

// ask starts the confirmation the action needs; an action that needs none runs.
func (m *Model) ask(ra RowAction, row Row, note string) tea.Cmd {
	if ra.Form != nil {
		title := strings.ToUpper(ra.Label[:1]) + ra.Label[1:] + " " + ra.Noun
		if !ra.Create {
			title += " " + cmp.Or(rowName(row), shortID(text(row["id"])))
		}
		f := &formState{title: title, act: &ra, row: row, about: About{Text: ra.Action.Warning}}
		if m.service && ra.Action.ServiceWarning != "" {
			f.about.Text = strings.TrimSpace(f.about.Text + " " + ra.Action.ServiceWarning)
		}
		project := m.project
		return m.startForm(f, func(ctx context.Context) ([]Step, error) { return ra.Form(ctx, project, row) })
	}
	p := &pending{act: ra, row: row, note: note}
	if m.service {
		p.note = strings.TrimSpace(note + " " + ra.Action.ServiceWarning)
	}
	switch ra.Action.Confirm {
	case action.ConfirmNone:
		return m.run(p)
	case action.ConfirmType:
		p.stage = stageName
		m.input.Prompt = fmt.Sprintf("Type %q to confirm: ", rowName(row))
		m.input.SetValue("")
		m.pending = p
		return m.input.Focus()
	}
	m.pending = p
	return nil
}

// run sends the action. The key was the confirmation; writes are never repeated.
func (m *Model) run(p *pending, fields ...string) tea.Cmd {
	m.clearPending()
	project, view := m.project, m.screen.view.Name
	return func() tea.Msg {
		report, err := p.act.Run(context.Background(), project, p.row, fields)
		return actionMsg{project: project, view: view, act: p.act, row: p.row, report: report, err: err}
	}
}

func (m *Model) onPendingKey(msg tea.KeyPressMsg) tea.Cmd {
	p, key := m.pending, msg.String()
	if key == "esc" {
		m.clearPending()
		return nil
	}
	if p.stage == stageAsk {
		if m.mode == modeText && slices.Contains([]string{"up", "down", "pgup", "pgdown"}, key) {
			m.viewport, _ = m.viewport.Update(msg)
			return nil
		}
		switch strings.ToLower(key) {
		case "y":
			return m.run(p, p.answers...)
		case "a":
			if p.act.Advanced {
				p.stage = stageFields
				m.input.Prompt = "Fields as field=value, separated by spaces: "
				m.input.SetValue("")
				return m.input.Focus()
			}
		}
		m.clearPending()
		return nil
	}
	if key != "enter" {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return cmd
	}

	typed := strings.TrimSpace(m.input.Value())
	if p.stage == stageCount {
		if typed != strconv.Itoa(len(p.bulk)) {
			m.clearPending()
			m.message = "not confirmed, nothing was changed"
			return nil
		}
		return m.runBulk(p)
	}
	if p.stage == stageName {
		if typed != rowName(p.row) {
			m.clearPending()
			m.message = "not confirmed, nothing was changed"
			return nil
		}
		return m.run(p)
	}
	return m.run(p, strings.Fields(typed)...)
}

func (m *Model) onAction(msg actionMsg) tea.Cmd {
	if m.form != nil && m.form.sending {
		if msg.err != nil {
			return m.formFailed(msg.err)
		}
		m.form = nil
	}
	// The next refresh shows what the action changed.
	m.screen.lastAttempt = time.Time{}
	m.staleLists()
	if msg.project != m.project && !msg.act.Copy {
		m.message = fmt.Sprintf("In project %s: done: %s %s", clean(msg.project), msg.act.Label, msg.act.Noun)
		if msg.err != nil {
			m.message = fmt.Sprintf("In project %s: %s", clean(msg.project), clean(msg.err.Error()))
		}
		return nil
	}
	if errors.Is(msg.err, action.ErrScheduleHasRun) {
		for _, ra := range m.screen.view.Actions {
			if msg.act.Instead != "" && ra.Action.ID == msg.act.Instead && ra.why(msg.row) == "" {
				return m.ask(ra, msg.row, action.ErrScheduleHasRun.Error()+".")
			}
		}
	}
	// here is set when the action ended on the screen it started on.
	here := msg.view == m.screen.view.Name
	switch {
	case msg.err != nil:
		m.message = msg.err.Error()
	case msg.act.Page && here && m.pageShows(msg.row):
		// The page on show reads the new state itself.
		m.message = fmt.Sprintf("Done: %s %s", msg.act.Label, msg.act.Noun)
	case msg.act.Page && here:
		return m.openItem(itemRef{view: msg.view, id: text(msg.row["id"])})
	case msg.report != "" && msg.act.Copy:
		m.showText(msg.act.Label+" "+msg.act.Noun+": shown once, copy it now", msg.report)
		m.copy = msg.report
	case msg.report != "":
		m.showText(msg.act.Label+" "+msg.act.Noun, msg.report)
	default:
		m.message = fmt.Sprintf("Done: %s %s", msg.act.Label, msg.act.Noun)
		for _, link := range m.screen.view.Links {
			if here && link.Key == msg.act.Then {
				m.offer(m.message, "View "+strings.ToLower(link.Label), func(m *Model) tea.Cmd { return m.open(link.target(msg.row)) })
			}
		}
	}
	return nil
}

// offer makes v open something, and shows it on the message line in place of a message.
func (m *Model) offer(message, label string, open func(m *Model) tea.Cmd) {
	m.message, m.next = "", &nextStep{message: message, label: label, open: open}
}

// pageShows tells whether the details page on show is the one of the row.
func (m *Model) pageShows(r Row) bool {
	shown, ok := m.pageRow()
	return m.screen.panel && ok && text(shown["id"]) == text(r["id"])
}

// enterTarget is the screen Enter opens on the row, named after it; false when the row opens nothing.
func enterTarget(v View, r Row) (Target, bool) {
	if v.Open == nil {
		return Target{}, false
	}
	target := v.Open(r)
	target.Name = cmp.Or(rowName(r), text(r["run_id"]), text(r["id"]))
	return target, target.Screen != ""
}

// pendingText is the question the pending action asks, and its choices or the input for the answer.
func (m *Model) pendingText() string {
	p := m.pending
	label := strings.ToUpper(p.act.Label[:1]) + p.act.Label[1:]
	if p.stage == stageCount {
		out := fmt.Sprintf("%s %s %d %ss? %s", p.note, label, len(p.bulk), p.act.Noun, p.act.Action.Warning)
		return strings.TrimSpace(out) + "\n" + m.input.View()
	}
	subject := cmp.Or(rowName(p.row), text(p.row["id"]))
	if subject != "" {
		subject = fmt.Sprintf(" %q", subject)
	}
	if given := slices.DeleteFunc(slices.Clone(p.answers), func(s string) bool { return s == "" }); len(given) > 0 {
		subject += " (" + strings.Join(given, ", ") + ")"
	}
	out := fmt.Sprintf("%s %s %s%s? %s", p.note, label, p.act.Noun, subject, p.act.Action.Warning)
	if p.stage != stageAsk {
		return strings.TrimSpace(out) + "\n" + m.input.View()
	}
	choices := "[y]es / [N]o"
	if p.act.Advanced {
		choices += " / [a] advanced fields"
	}
	return strings.TrimSpace(out) + "\n" + choices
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

// open goes down to the target Enter opens on the row, and keeps the screen it left to go back to.
func (m *Model) open(target Target) tea.Cmd {
	m.next = nil
	m.back = append(m.back, entry{m.screen, m.project})
	var project tea.Cmd
	if target.Project != "" {
		project = m.switchProject(target.Project)
	}
	m.screen = screen{view: m.views[slices.IndexFunc(m.views, func(v View) bool { return v.Name == target.Screen })], sortCol: -1, scope: target.Scope, from: target.Name, want: target.Select}
	m.gen++
	return tea.Batch(project, m.fetch(false))
}

// goBack returns to the screen Enter came down from, and to its project.
func (m *Model) goBack() tea.Cmd {
	m.next = nil
	last := m.back[len(m.back)-1]
	m.back = m.back[:len(m.back)-1]
	var project tea.Cmd
	if last.project != m.project {
		project = m.switchProject(last.project)
	}
	m.screen = last.screen
	// An answer that came while the screen was away was dropped: read it again.
	if rel := m.screen.related; rel != nil && !rel.loaded {
		m.screen.related = nil
	}
	m.viewport.GotoTop()
	m.gen++
	return tea.Batch(project, m.fetch(false))
}

// switchTo opens the screen in the project under its home, with no scope and no filters.
func (m *Model) switchTo(slug, screenName string) tea.Cmd {
	m.back, m.mode, m.copy, m.next = m.screensAbove(screenName, slug), modeList, "", nil
	m.screen = screen{view: m.views[slices.IndexFunc(m.views, func(v View) bool { return v.Name == screenName })], sortCol: -1}
	m.gen++
	if slug == m.project {
		return m.fetch(false)
	}
	return tea.Batch(m.switchProject(slug), m.fetch(false))
}

// switchProject makes the project current and reloads the header. A project is remembered, so the next start opens on it.
func (m *Model) switchProject(slug string) tea.Cmd {
	m.project, m.granted, m.permissions = slug, nil, "…"
	m.forgetLists()
	if slug == "" {
		return m.loadHeader()
	}
	return tea.Batch(m.loadHeader(), func() tea.Msg {
		return savedMsg{cli.UpdateConfig(func(c *cli.Config) { c.CurrentProject = slug })}
	})
}

func (m *Model) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	return v
}
