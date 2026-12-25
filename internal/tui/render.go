package tui

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	statusGreen  = lipgloss.Color("2")
	statusYellow = lipgloss.Color("3")
	statusRed    = lipgloss.Color("1")
	statusGrey   = lipgloss.Color("8")
)

var (
	bold  = lipgloss.NewStyle().Bold(true)
	faint = lipgloss.NewStyle().Faint(true)
)

const help = ` :       go to a screen, such as :projects
 /       filter the loaded rows; /key=value filters in the API
 Enter   open what is under the row, or its details
 d       details of the row
 y       the row as YAML
 s, S    sort by the next column, reverse the order
 Esc     back, or clear the filter
 ?       this help
 :q      quit (ctrl+c too)`

// clean drops control characters: text from a customer's cloud must not move
// the cursor or send commands to the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// text is a field of a row as one line of cleaned text.
func text(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return clean(v)
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case []any:
		names := make([]string, len(v))
		for i, item := range v {
			name, ok := item.(string)
			if !ok {
				names = nil
				break
			}
			names[i] = name
		}
		if len(names) > 0 {
			return clean(strings.Join(names, ", "))
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return clean(fmt.Sprint(v))
	}
	return clean(string(b))
}

// details is a row as `key: value` lines, sorted by key. explain replaces the text of a field or adds a line.
func details(r Row, explain map[string]string) string {
	lines := make(map[string]string, len(r)+len(explain))
	for k, v := range r {
		lines[clean(k)] = text(v)
	}
	for k, v := range explain {
		lines[clean(k)] = clean(v)
	}
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(lines)) {
		fmt.Fprintf(&b, "%s: %s\n", k, lines[k])
	}
	return b.String()
}

func statusColour(status string) lipgloss.Style {
	switch status {
	case "AVAILABLE", "STATUS_OK", "ENABLED", "ACTIVE":
		return lipgloss.NewStyle().Foreground(statusGreen)
	case "QUEUED", "IN_PROGRESS", "STATUS_PENDING", "INVITED":
		return lipgloss.NewStyle().Foreground(statusYellow)
	case "FAILED", "STATUS_FAILED", "STATUS_DEGRADED", "MISSING":
		return lipgloss.NewStyle().Foreground(statusRed)
	}
	return lipgloss.NewStyle().Foreground(statusGrey)
}

// tableLines draws the column header and the rows from the offset on, at most window lines.
func (m *Model) tableLines(rows []Row, window int) []string {
	s := &m.screen
	titles := make([]string, len(s.view.Columns))
	widths := make([]int, len(titles))
	for i, c := range s.view.Columns {
		titles[i] = c.Title
		if i == s.sortCol && s.desc {
			titles[i] += "▼"
		} else if i == s.sortCol {
			titles[i] += "▲"
		}
		widths[i] = lipgloss.Width(titles[i])
		for _, r := range rows {
			widths[i] = max(widths[i], lipgloss.Width(text(lookup(r, c.Key))))
		}
		widths[i] = min(widths[i], 40)
	}
	total := 1 + 2*(len(widths)-1)
	for _, w := range widths {
		total += w
	}
	for total > m.width {
		widest := slices.Index(widths, slices.Max(widths))
		if widths[widest] <= 4 {
			break
		}
		widths[widest]--
		total--
	}

	lines := []string{" "}
	for i, title := range titles {
		lines[0] += bold.Render(ansi.Truncate(title, widths[i], "…")) + strings.Repeat(" ", max(0, widths[i]-lipgloss.Width(title))) + "  "
	}
	for i := s.offset; i < min(s.offset+window-1, len(rows)); i++ {
		line := " "
		if i == s.cursor {
			line = bold.Render(">")
		}
		for j, c := range s.view.Columns {
			full := text(lookup(rows[i], c.Key))
			cell := ansi.Truncate(full, widths[j], "…")
			pad := strings.Repeat(" ", max(0, widths[j]-lipgloss.Width(cell)))
			switch {
			case c.Status:
				line += statusColour(full).Render(cell) + pad
			case i == s.cursor:
				line += bold.Render(cell) + pad
			default:
				line += cell + pad
			}
			line += "  "
		}
		lines = append(lines, line)
	}
	return lines
}

// pairs is the filters as key=value, sorted by key.
func pairs(filters map[string]string) []string {
	out := make([]string, 0, len(filters))
	for _, k := range slices.Sorted(maps.Keys(filters)) {
		out = append(out, k+"="+filters[k])
	}
	return out
}

// frame is the whole screen: header, title, body and footer, height lines of at most width.
func (m *Model) frame() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	s := &m.screen

	apiStatus := bold.Render("API ...")
	if s.err != nil {
		apiStatus = lipgloss.NewStyle().Foreground(statusRed).Render("API failing")
	} else if s.loaded {
		apiStatus = lipgloss.NewStyle().Foreground(statusGreen).Render("API ok")
	}
	project := "project: none"
	if m.project != "" {
		project = "project: " + clean(m.project) + "  " + clean(m.permissions)
	}
	left := ansi.Truncate(" "+bold.Render("Trustattic")+"  "+clean(m.account)+"   "+project, max(0, m.width-lipgloss.Width(apiStatus)-2), "…")
	header := left + strings.Repeat(" ", max(1, m.width-lipgloss.Width(left)-lipgloss.Width(apiStatus)-1)) + apiStatus

	window := max(1, m.height-3)
	var title string
	var body []string
	footer := faint.Render(" <esc> back  <up/down> scroll")
	if m.mode == modeText {
		title = " " + bold.Render(m.textTitle)
		body = strings.Split(m.viewport.View(), "\n")
	} else {
		rows := m.visible()
		title = " " + bold.Render(s.view.Title)
		if filters := slices.Concat(pairs(s.scope), pairs(s.filters)); len(filters) > 0 {
			title += " (" + clean(strings.Join(filters, ",")) + ")"
		}
		if s.text != "" {
			title += " /" + clean(s.text)
		}
		if s.loaded {
			title += "  " + strconv.Itoa(len(rows))
			if s.total > len(s.rows) {
				title += " of " + strconv.Itoa(s.total)
			}
			if len(s.rows) >= maxRows && s.total > maxRows {
				title += "  showing the first " + strconv.Itoa(maxRows) + " rows"
			}
			age := time.Since(s.loadedAt).Round(time.Second)
			if s.err != nil {
				title += "  showing data from " + age.String() + " ago, refresh failed: " + clean(s.err.Error())
			} else {
				title += "  refreshed " + age.String() + " ago"
			}
		}
		footer = faint.Render(" <enter> open  <d> details  <y> yaml  </> filter  <:> go to  <s> sort  <?> help")

		switch {
		case !s.loaded && s.err != nil:
			body = strings.Split(ansi.Wrap(" Failed: "+clean(s.err.Error())+"\n Retrying every "+m.interval().String()+".", m.width, ""), "\n")
		case !s.loaded:
			body = []string{" Loading…"}
		case len(rows) == 0:
			body = []string{" No rows."}
		default:
			body = m.tableLines(rows, window)
		}
	}
	if m.promptKind != 0 {
		footer = m.input.View()
	} else if m.message != "" {
		footer = " " + clean(m.message)
	}

	lines := append([]string{header, title}, body[:min(len(body), window)]...)
	for len(lines) < m.height-1 {
		lines = append(lines, "")
	}
	lines = append(lines, footer)
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, m.width, "…")
	}
	return strings.Join(lines, "\n")
}
