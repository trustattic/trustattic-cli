package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

// startApp opens the app on the fake platform, with the config in a temporary home.
func startApp(t *testing.T, project string) (*Model, *fake) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	api, platform := fullAPI(t)
	m := NewApp(api, project)
	send(m, tea.WindowSizeMsg{Width: 160, Height: 30})
	settle(m, m.Init())
	return m, platform
}

func title(m *Model) string { return strings.Split(frame(m), "\n")[1] }

func header(m *Model) string { return strings.Split(frame(m), "\n")[0] }

func goTo(m *Model, screen string) {
	typ(m, ":"+screen)
	press(m, tea.KeyEnter)
}

func TestNewApp_OpensOnConnectionsOrProjects(t *testing.T) {
	m, _ := startApp(t, "shop")
	require.Contains(t, title(m), "Connections")
	require.Contains(t, frame(m), "prod-aws")

	m, _ = startApp(t, "")
	require.Contains(t, title(m), "Projects")
	require.Contains(t, header(m), "project: none")
	require.Contains(t, frame(m), "Acme")
}

func TestDrill_DownTheDesignOrder(t *testing.T) {
	m, platform := startApp(t, "shop")

	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Resources")
	require.Contains(t, title(m), "connection_id="+connID)
	require.True(t, platform.has("/project/shop/resource", "connection_id", connID))
	require.Contains(t, frame(m), "orders-db")

	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Backups")
	require.True(t, platform.has("/project/shop/backup", "resource_id", resID))

	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Restores")
	require.True(t, platform.has("/project/shop/restore", "backup_id", backupID))

	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Details", "a restore has no children")
}

func TestDrill_EscGoesBackOneScreenAtATime(t *testing.T) {
	m, _ := startApp(t, "shop")
	press(m, tea.KeyEnter)
	press(m, tea.KeyEnter)
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Restores")

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Backups")
	require.Contains(t, title(m), "resource_id="+resID, "the scope of the screen it went back to")
	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Resources")
	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Connections")
	require.NotContains(t, title(m), "connection_id")

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Connections", "nothing is left to go back to")
}

func TestEsc_ClearsTheFilterBeforeGoingBack(t *testing.T) {
	m, _ := startApp(t, "shop")
	press(m, tea.KeyEnter)
	typ(m, "/orders")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "/orders")

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Resources")
	require.NotContains(t, title(m), "/orders")
	require.Contains(t, title(m), "connection_id="+connID, "the scope is not a filter")

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Connections")
}

func TestColon_StartsAgain(t *testing.T) {
	m, _ := startApp(t, "shop")
	press(m, tea.KeyEnter)
	require.Contains(t, title(m), "Resources")

	goTo(m, "projects")
	require.Contains(t, title(m), "Projects")
	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Projects", "`:` leaves no way back")
}

func TestDrill_ProjectSwitchesAndIsRemembered(t *testing.T) {
	m, platform := startApp(t, "")
	typ(m, "j")
	press(m, tea.KeyEnter)

	require.Contains(t, title(m), "Connections")
	require.Contains(t, header(m), "project: acme")
	_, asked := platform.query("/project/acme/connection")
	require.True(t, asked)
	cfg, err := cli.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "acme", cfg.CurrentProject)

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Projects")
	require.Contains(t, header(m), "project: none", "back to where no project was open")
}

func TestDrill_RunsToBackups(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "schedules")
	press(m, tea.KeyEnter)

	require.Contains(t, title(m), "Runs")
	_, asked := platform.query("/project/shop/schedule/" + schedID + "/history")
	require.True(t, asked)
	require.Contains(t, frame(m), "COMPLETED")

	press(m, tea.KeyEnter)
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
	require.Contains(t, frame(m), goneID)
	require.NotContains(t, frame(m), connID, "the connection that exists is not listed")

	typ(m, "d")
	require.Contains(t, frame(m), "missing_connection_ids: "+goneID)
}

func TestDetails_ResourceTags(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "resources")
	typ(m, "d")
	require.Contains(t, frame(m), "tags: env:prod, team:a, team:b, owner")
}

func TestDetails_BackupRestore(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "backups")
	typ(m, "d")
	require.Contains(t, frame(m), "restore: This backup can be restored")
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
