package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func backupRow(more string) string {
	return fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","provider_resource_id":"db-1","provider_region":"eu-west-1","provider_kind":"aws","status":"AVAILABLE","restorable":true,"created_internally":true,"created_at":"2026-12-26T02:00:00Z"%s}`, backupID, more)
}

func TestHold_AsksForAReasonAndHolds(t *testing.T) {
	for reason, body := range map[string]string{"audit": `{"reason":"audit"}`, "": `{}`} {
		m, platform := startAppWith(t, "shop", withRoute("PUT /project/p/backup/"+backupID+"/hold", backupRow(`,"held":true`)))
		goTo(m, "backups")
		require.Contains(t, keysOf(m), "<h> Hold")

		typ(m, "h")
		require.Contains(t, footer(m), "Reason")
		require.Contains(t, footer(m), "until you release it")
		if reason != "" {
			fill(m, reason)
		}
		press(m, tea.KeyEnter)
		require.Contains(t, footer(m), "[y]es / [N]o")
		require.NotContains(t, footer(m), "()", "no reason leaves no empty brackets")
		require.Empty(t, platform.changes(), "nothing is sent before the yes")
		typ(m, "y")

		got := platform.changes()
		require.Len(t, got, 1)
		require.Equal(t, "PUT", got[0].Method)
		require.Equal(t, "/project/shop/backup/"+backupID+"/hold", got[0].Path)
		require.JSONEq(t, body, got[0].Body)
		require.Contains(t, footer(m), "Done: hold backup")
	}
}

func TestHold_AHeldBackupShowsWhyAndIsReleasedAfterAYes(t *testing.T) {
	held := backupRow(`,"held":true,"held_at":"2026-12-28T10:00:00Z","hold_reason":"audit of 2026"`)
	m, platform := startAppWith(t, "shop", func(f *fake) {
		f.routes["/project/p/backup"] = list(held)
		f.routes["DELETE /project/p/backup/"+backupID+"/hold"] = backupRow(`,"held":false`)
	})
	goTo(m, "backups")
	require.Contains(t, keysOf(m), "<h> Release")

	press(m, tea.KeyEnter)
	require.Contains(t, frame(m), "audit of 2026")
	require.Contains(t, frame(m), "Held since")
	press(m, tea.KeyEscape)

	typ(m, "h")
	require.Contains(t, footer(m), "Retention may delete the backup")
	typ(m, "n")
	require.Empty(t, platform.changes())

	typ(m, "h")
	typ(m, "y")
	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "DELETE", got[0].Method)
	require.Equal(t, "/project/shop/backup/"+backupID+"/hold", got[0].Path)
	require.Contains(t, footer(m), "Done: release backup")
}

func TestHold_ReadOnlyAndTheFilter(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "backups")
	typ(m, "/held=true")
	press(m, tea.KeyEnter)
	require.True(t, platform.has("/project/shop/backup", "held", "true"), "%v", platform.requests())

	t.Setenv("TRUSTATTIC_READONLY", "1")
	typ(m, "h")
	require.Contains(t, footer(m), "read-only")
	require.Empty(t, platform.changes())
}
