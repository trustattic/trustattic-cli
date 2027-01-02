package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/client"
	"golang.org/x/sync/errgroup"
)

// Link is a screen of related items a row opens with a key, such as the backups of a resource.
type Link struct {
	Key, Label string
	Open       func(r Row) Target
}

// linkTo is a link to the screen, narrowed by one API filter to a field of the row.
func linkTo(key, label, screen, filter, field string) Link {
	return Link{key, label, func(r Row) Target { return Target{Screen: screen, Scope: map[string]string{filter: text(r[field])}} }}
}

func (m *Model) viewIndex(name string) int {
	return slices.IndexFunc(m.views, func(v View) bool { return v.Name == name })
}

// screensAbove are the screens over a screen nothing was opened from: the projects, and the home of the project.
func (m *Model) screensAbove(name, project string) []entry {
	var parents []string
	if v := m.viewIndex(name); v >= 0 && !m.views[v].Global {
		parents = []string{"projects"}
		if name != "home" {
			parents = append(parents, "home")
		}
	}
	var out []entry
	for _, parent := range parents {
		if i := m.viewIndex(parent); i >= 0 {
			out = append(out, entry{screen{view: m.views[i], sortCol: -1}, project})
		}
	}
	return out
}

// onLinkKey opens a screen of related items of the row; ok is false when the key is no link.
func (m *Model) onLinkKey(key string) (cmd tea.Cmd, ok bool) {
	for _, link := range m.screen.view.Links {
		if link.Key == key {
			row, hasRow := m.pageRow()
			if !hasRow {
				return nil, true
			}
			return m.open(link.target(row)), true
		}
	}
	return nil, false
}

// target is what the link opens on the row, named after it.
func (l Link) target(r Row) Target {
	target := l.Open(r)
	target.Name = cmp.Or(rowName(r), text(r["provider_resource_id"]), text(r["run_id"]), text(r["id"]))
	return target
}

// addFromHome makes a new item of the row under the cursor of the home screen, on the screen of the item.
func (m *Model) addFromHome() tea.Cmd {
	row, ok := m.pageRow()
	if !ok {
		return nil
	}
	name := text(row["area"])
	switch name {
	case "resources", "backups":
		name = "schedules"
	case "connections", "schedules", "members":
	default:
		m.message = "nothing can be added here: n adds a connection, a schedule or a member"
		return nil
	}
	opened := m.open(Target{Screen: name})
	if cmd, ok := m.onOpenKey("n"); ok {
		return tea.Batch(opened, cmd)
	}
	cmd, _ := m.onActionKey("n")
	return tea.Batch(opened, cmd)
}

// homeView is the menu of the project: its screens with what is in each. Enter opens one.
func homeView(api client.ClientWithResponsesInterface) View {
	return View{
		Name:      "home",
		Short:     "overview",
		OpenLabel: "Open",
		Title:     "Home",
		Action:    "overview.show",
		ID:        "area",
		Columns: []Column{
			{Title: "SECTION", Key: "title", NoSort: true},
			{Title: "STATE", Key: "state", Status: true, NoSort: true},
			{Title: "SUMMARY", Key: "summary", NoSort: true, Wide: true},
		},
		Fetch: inProject(func(ctx context.Context, q Query) (Page, error) { return homePage(ctx, api, q.Project) }),
		Open:  func(r Row) Target { return Target{Screen: text(r["area"])} },
	}
}

func homePage(ctx context.Context, api client.ClientWithResponsesInterface, project string) (Page, error) {
	var sums []action.OverviewRow
	totals := make([]string, 3)
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		sums, err = action.Overview(ctx, api, project, time.Now())
		return err
	})
	g.Go(func() error {
		// The API can give the size of the page as the total of the resources, so all of them are read.
		if body, err := action.ListAll(ctx, action.ResourceFetch(api, project, client.ResourceGetParams{})); err == nil {
			var list struct{ Meta client.Meta }
			if json.Unmarshal(body, &list) == nil {
				totals[0] = plural(list.Meta.Total, "resource")
			}
		}
		return nil
	})
	for i, count := range []struct {
		noun  string
		fetch action.Fetch
	}{
		{"backup", action.BackupFetch(api, project, client.BackupGetParams{})},
		{"restore", action.RestoreFetch(api, project, client.RestoreGetParams{})},
	} {
		g.Go(func() error {
			// A count that fails leaves the menu usable.
			if page, err := listPage(ctx, Query{Page: 1, PerPage: 1}, count.fetch); err == nil {
				totals[i+1] = plural(page.Total, count.noun)
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return Page{}, err
	}

	sum := map[string]action.OverviewRow{}
	for _, s := range sums {
		sum[s.Area] = s
	}
	backups := "failed backups: " + sum["failures"].Summary
	if totals[1] != "" {
		backups = totals[1] + ", " + backups
	}
	rows := []Row{
		{"area": "connections", "title": "Connections", "state": sum["connections"].State, "summary": sum["connections"].Summary},
		{"area": "resources", "title": "Resources", "state": "", "summary": totals[0]},
		{"area": "schedules", "title": "Schedules", "state": sum["schedules"].State, "summary": sum["schedules"].Summary},
		{"area": "backups", "title": "Backups", "state": sum["failures"].State, "summary": backups},
		{"area": "restores", "title": "Restores", "state": "", "summary": totals[2]},
		{"area": "notifications", "title": "Notifications", "state": sum["notifications"].State, "summary": sum["notifications"].Summary},
		{"area": "activity", "title": "Activity", "state": "", "summary": "who did what in the project"},
		{"area": "members", "title": "Members", "state": "", "summary": "who has access to the project"},
	}

	note := statusColour("PROTECTED").Render("Protected") + ": " + sum["protection"].Summary
	if sum["protection"].State != "PROTECTED" {
		note = statusColour("AT RISK").Render("At risk") + ": " + sum["protection"].Summary
	}
	switch {
	case sum["connections"].Summary == "no connection":
		note += ". Start with a connection: press n on Connections"
	case sum["schedules"].Summary == "no schedule":
		note += ". Next, back it up: press n on Schedules"
	}
	return Page{Rows: rows, Total: len(rows), Note: note}, nil
}

// waits tells whether the item is in a state that ends by itself, so its page is read again.
func waits(r Row) bool {
	return slices.Contains([]string{"STATUS_PENDING", "QUEUED", "PENDING", "IN_PROGRESS"}, text(r["status"]))
}

// moveInPage goes to the next or previous link of the page when it is on screen, and scrolls to it by lines when it is not.
func (m *Model) moveInPage(by int) {
	s := &m.screen
	_, at := m.renderPage(max(1, m.width-2))
	top, bottom := m.viewport.YOffset(), m.viewport.YOffset()+m.viewport.Height()
	next := s.focus + by
	if s.focus > len(at) || (s.focus > 0 && (at[s.focus-1] < top || at[s.focus-1] >= bottom)) || s.focus == 0 {
		// Nothing on screen has the focus: start from the edge the person moves away from.
		next = 0
		for i, line := range at {
			if line >= top && line < bottom && (next == 0 || by < 0) {
				next = i + 1
			}
		}
	}
	if next >= 1 && next <= len(at) && at[next-1] >= top-1 && at[next-1] <= bottom {
		s.focus = next
		m.viewport.EnsureVisible(at[next-1], 0, 0)
		return
	}
	if by > 0 {
		m.viewport.ScrollDown(1)
	} else {
		m.viewport.ScrollUp(1)
	}
}

// accessLines are what Trustattic can do with each resource type, from the report of the last check.
func accessLines(report map[string]any) page {
	var p page
	types := asMap(report["resource_types"])
	for _, resourceType := range slices.Sorted(maps.Keys(types)) {
		capabilities := asMap(types[resourceType])
		var can, cannot []string
		note := func(what string, result map[string]any) {
			switch text(result["status"]) {
			case "OK":
				can = append(can, what)
			case "NOK":
				cannot = append(cannot, what)
			}
		}
		note("read", asMap(capabilities["read"]))
		note("scan backups", asMap(capabilities["scan_backups"]))
		for _, c := range []struct{ key, verb string }{{"backup", "back up"}, {"restore", "restore"}} {
			results := asMap(capabilities[c.key])
			for _, backupType := range slices.Sorted(maps.Keys(results)) {
				note(fmt.Sprintf("%s (%s)", c.verb, typeLabel(backupType)), asMap(results[backupType]))
			}
		}
		var parts []string
		if len(can) > 0 {
			parts = append(parts, "can "+strings.Join(can, ", "))
		}
		if len(cannot) > 0 {
			parts = append(parts, "cannot "+strings.Join(cannot, ", "))
		}
		p.add(typeLabel(resourceType), strings.Join(parts, "; "), nil)
	}
	return p
}

// resourceCountLink is how many resources the connection has, as a link; empty until the list is read.
func (m *Model) resourceCountLink(id string) (string, *stop) {
	n, err := strconv.Atoi(m.resourceCount(id))
	if err != nil {
		return "", nil
	}
	return plural(n, "resource"), tableLink("resources", "connection_id", id)
}
