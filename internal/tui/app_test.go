package tui

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// startApp opens the app on the fake platform, with the config in a temporary home.
func startApp(t *testing.T, project string) (*Model, *fake) {
	t.Helper()
	return startAppWith(t, project, func(*fake) {})
}

// startAppWith is startApp after setup has changed what the fake platform answers.
func startAppWith(t *testing.T, project string, setup func(*fake)) (*Model, *fake) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	api, platform := fullAPI(t)
	setup(platform)
	m := NewApp(api, project, "test")
	send(m, tea.WindowSizeMsg{Width: 160, Height: 30})
	settle(m, m.Init())
	return m, platform
}

// frameLines is the frame split by line.
func frameLines(m *Model) []string { return strings.Split(frame(m), "\n") }

// titleIndex is the line of the table's top border.
func titleIndex(m *Model) int {
	return slices.IndexFunc(frameLines(m), func(l string) bool { return strings.HasPrefix(l, "┌") })
}

// title is the top border of the table, with the title of the screen in it.
func title(m *Model) string {
	if i := titleIndex(m); i >= 0 {
		return frameLines(m)[i]
	}
	return ""
}

// header is every line above the table: the info, the numbers and the key menu.
func header(m *Model) string {
	if i := titleIndex(m); i >= 0 {
		return strings.Join(frameLines(m)[:i], "\n")
	}
	return ""
}

// keysOf is the header with the runs of spaces that align its columns made one, so "<r> Run" finds the key.
func keysOf(m *Model) string { return spaces.ReplaceAllString(header(m), " ") }

var spaces = regexp.MustCompile(` {2,}`)

// footer is the breadcrumbs and the message, and the table while a question or a form is open over it.
func footer(m *Model) string {
	lines := frameLines(m)
	out := strings.Join(lines[len(lines)-2:], "\n")
	if m.pending != nil || m.form != nil {
		out = strings.Join(lines[max(0, titleIndex(m)):], "\n")
	}
	return out
}

func goTo(m *Model, screen string) {
	typ(m, ":"+screen)
	press(m, tea.KeyEnter)
}

func TestHome_CountsTheResourcesAndAsksTheAPIForTheOtherTotals(t *testing.T) {
	resources := strings.Join([]string{resourceNamed(resID, "orders-db"), resourceNamed(newResID, "fresh-db")}, ",")
	m, platform := startAppWith(t, "shop", withRoute("/project/p/resource", `{"data":[`+resources+`],"meta":{"total":1}}`))

	require.Contains(t, frame(m), "2 resources", "the total of the API can be the size of the page")
	require.True(t, platform.has("/project/shop/backup", "per_page", "1"))
	require.True(t, platform.has("/project/shop/restore", "per_page", "1"))
}

func TestNewApp_OpensOnHomeOrProjects(t *testing.T) {
	m, _ := startApp(t, "shop")
	require.Contains(t, title(m), "Home")

	m, _ = startApp(t, "")
	require.Contains(t, title(m), "Projects")
	require.Contains(t, header(m), "Project: none")
	require.Contains(t, frame(m), "Acme")
}

func TestDrill_LinksGoDownTheDesignOrder(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "connections")
	require.Contains(t, keysOf(m), "<R> Resources")

	typ(m, "R")
	require.Contains(t, title(m), "Resources")
	require.Contains(t, title(m), "(shop/prod-aws)")
	require.True(t, platform.has("/project/shop/resource", "connection_id", connID))
	require.Contains(t, frame(m), "orders-db")

	typ(m, "B")
	require.Contains(t, title(m), "Backups")
	require.True(t, platform.has("/project/shop/backup", "resource_id", resID))

	typ(m, "T")
	require.Contains(t, title(m), "Restores")
	require.True(t, platform.has("/project/shop/restore", "backup_id", backupID))
}

func TestEnter_ShowsTheDetailsOfEveryItem(t *testing.T) {
	for screen, want := range map[string]string{
		"connections": "View resources", "resources": "View backups", "schedules": "View history", "backups": "View restores", "restores": "Source",
	} {
		m, _ := startApp(t, "shop")
		send(m, tea.WindowSizeMsg{Width: 160, Height: 60})
		goTo(m, screen)
		press(m, tea.KeyEnter)
		require.Contains(t, title(m), "Details", screen)
		require.Contains(t, frame(m), want, screen)
	}
}

func TestLinks_OpenFromTheDetailsToo(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "resources")
	press(m, tea.KeyEnter)
	typ(m, "T")
	require.Contains(t, title(m), "Restores(shop/orders-db)")
	require.True(t, platform.has("/project/shop/restore", "original_resource_id", resID))
	typ(m, "q")
	require.Contains(t, title(m), "Details(Resources/orders-db)")
}

func TestKeys_ArrowsAndTabStayOnTheScreen(t *testing.T) {
	m, _ := startApp(t, "shop")
	for _, screen := range []string{"home", "resources"} {
		goTo(m, screen)
		before := title(m)
		for _, key := range []rune{tea.KeyRight, tea.KeyLeft, tea.KeyTab} {
			press(m, key)
			require.Equal(t, before, title(m))
		}
	}
}

func TestDrill_EscAndQGoBackOneScreenAtATime(t *testing.T) {
	for _, back := range []tea.KeyPressMsg{{Code: tea.KeyEscape}, {Code: 'q', Text: "q"}} {
		m, _ := startApp(t, "shop")
		goTo(m, "connections")
		typ(m, "RBT")
		require.Contains(t, title(m), "Restores")

		send(m, back)
		require.Contains(t, title(m), "Backups")
		require.Contains(t, title(m), "(shop/orders-db)", "the scope of the screen it went back to")
		send(m, back)
		require.Contains(t, title(m), "Resources")
		send(m, back)
		require.Contains(t, title(m), "Connections")
		require.NotContains(t, title(m), "connection_id")
		send(m, back)
		require.Contains(t, title(m), "Home")
		send(m, back)
		require.Contains(t, title(m), "Projects")
		send(m, back)
		require.Contains(t, title(m), "Projects", "nothing is left to go back to")
	}
}

func TestEsc_ClearsTheFilterBeforeGoingBack(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "connections")
	typ(m, "R")
	typ(m, "/orders")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "/orders")

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Resources")
	require.NotContains(t, title(m), "/orders")
	require.Contains(t, title(m), "(shop/prod-aws)", "the scope is not a filter")

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Connections")
}

func TestColon_EscComesBack(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "connections")
	typ(m, "R")
	goTo(m, "projects")
	require.Contains(t, title(m), "Projects")
	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Resources(shop/prod-aws)", "the screen the jump left")
}

func TestDrill_ProjectSwitchesAndIsRemembered(t *testing.T) {
	m, platform := startApp(t, "")
	typ(m, "j")
	press(m, tea.KeyEnter)

	require.Contains(t, title(m), "Home")
	require.Contains(t, header(m), "Project: acme")
	_, asked := platform.query("/project/acme/connection")
	require.True(t, asked)
	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "acme", cfg.CurrentProject)

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Projects")
	require.Contains(t, header(m), "Project: none", "back to where no project was open")
}

func TestDrill_RunsToBackups(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "schedules")
	typ(m, "H")

	require.Contains(t, title(m), "Runs")
	_, asked := platform.query("/project/shop/schedule/" + schedID + "/history")
	require.True(t, asked)
	require.Contains(t, frame(m), "Completed")

	typ(m, "B")
	require.Contains(t, title(m), "Backups")
	require.True(t, platform.has("/project/shop/backup", "run_id", runUUID), "the short run id of the row, as the UUID")
}

func TestRuns_WithoutAScheduleSaysSo(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "runs")
	require.Contains(t, frame(m), "open one on :schedules")
}

func TestDrill_AccountsToTokens(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "accounts")
	require.Contains(t, frame(m), "Jane")
	require.Contains(t, frame(m), "jane@example.com", "the account is nested in the row")

	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Tokens")
	_, asked := platform.query("/account/" + meID + "/token")
	require.True(t, asked)
	require.Contains(t, frame(m), "ci")
}

func TestEnter_LeafShowsDetails(t *testing.T) {
	for _, screen := range []string{"restores", "activity", "members", "tokens"} {
		t.Run(screen, func(t *testing.T) {
			m, _ := startApp(t, "shop")
			goTo(m, screen)
			press(m, tea.KeyEnter)
			require.Contains(t, title(m), "Details")
		})
	}
}

func TestSchedules_ShowDeletedConnections(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "schedules")
	require.Contains(t, frame(m), "nightly")
	require.Contains(t, frame(m), "1 deleted connection")
	require.NotContains(t, frame(m), connID, "the connection that exists is not listed")

	typ(m, "y")
	require.Contains(t, frame(m), goneID, "the YAML still has the ids")
}

func TestDetails_ResourceTags(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "resources")
	typ(m, "d")
	f := frame(m)
	require.Regexp(t, `env\s+prod`, f)
	require.Regexp(t, `team\s+a, b`, f)
	require.Regexp(t, `owner\s+—`, f)
}

func TestDetails_BackupRestore(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "backups")
	typ(m, "d")
	typ(m, "G")
	require.Contains(t, frame(m), "This backup can be restored")
}

func TestSort_SkipsColumnsThatCannotSort(t *testing.T) {
	f := newFakeView(3, rowNames)
	f.Columns = []Column{{Title: "NAME", Key: "name"}, {Title: "KIND", Key: "kind", NoSort: true}, {Title: "ID", Key: "id"}}
	m := start(t, 120, 24, f.View)

	typ(m, "s")
	require.Contains(t, frame(m), "NAME▲")
	typ(m, "s")
	require.Contains(t, frame(m), "ID▲", "KIND cannot be sorted by")
	require.Equal(t, "id", f.asked()[2].OrderField)
	typ(m, "s")
	require.NotContains(t, frame(m), "▲")
	require.Empty(t, f.asked()[3].OrderField)
}
