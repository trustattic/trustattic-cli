package tui

import (
	"encoding/json"
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func ctrlD(m *Model) { send(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}) }

// withRoute makes the fake platform answer the route with the body.
func withRoute(path, body string) func(*fake) {
	return func(f *fake) { f.routes[path] = body }
}

func TestActions_RunAsksAndWarnsAboutCost(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "schedules")
	require.Contains(t, keysOf(m), "<r> Run")

	typ(m, "r")
	require.Contains(t, footer(m), "nightly")
	require.Contains(t, footer(m), "costs money")
	typ(m, "n")
	require.Empty(t, platform.changes())
	require.NotContains(t, footer(m), "costs money")

	typ(m, "r")
	typ(m, "y")
	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, "/project/shop/schedule/"+schedID+"/run", got[0].Path)
	require.NotContains(t, footer(m), "costs money", "the prompt is closed")
}

func TestActions_PauseAsksAndSendsTheScheduleBack(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "schedules")
	require.Contains(t, keysOf(m), "<p> Pause")
	require.NotContains(t, keysOf(m), "<p> Resume")

	typ(m, "p")
	require.Empty(t, platform.changes(), "pause asks first")
	typ(m, "y")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.Equal(t, "/project/shop/schedule/"+schedID, got[0].Path)
	var list struct{ Data []map[string]any }
	require.NoError(t, json.Unmarshal([]byte(platform.routes["/project/p/schedule"]), &list))
	want := list.Data[0]
	want["status"] = "DISABLED"
	wantBody, err := json.Marshal(want)
	require.NoError(t, err)
	require.JSONEq(t, string(wantBody), got[0].Body)
}

func TestActions_ResumeDoesNotAsk(t *testing.T) {
	disabled := list(fmt.Sprintf(`{"id":%q,"name":"nightly","cron_expression":"0 2 * * *","status":"DISABLED","selector":{},"settings":{},"next_run":"2026-12-27T02:00:00Z"}`, schedID))
	m, platform := startAppWith(t, "shop", withRoute("/project/p/schedule", disabled))
	goTo(m, "schedules")
	require.Contains(t, keysOf(m), "<p> Resume")

	typ(m, "p")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.JSONEq(t, `{"id":"`+schedID+`","name":"nightly","cron_expression":"0 2 * * *","status":"ENABLED","selector":{},"settings":{},"next_run":"2026-12-27T02:00:00Z"}`, got[0].Body)
}

func TestActions_DeleteConnectionAsksForTheName(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "connections")
	require.Contains(t, keysOf(m), "<ctrl-d> Delete")

	ctrlD(m)
	require.Contains(t, footer(m), "prod-aws")
	require.Contains(t, footer(m), "nothing changes in the cloud account")
	typ(m, "prod")
	press(m, tea.KeyEnter)
	require.Empty(t, platform.changes(), "another name sends nothing")

	ctrlD(m)
	typ(m, "prod-aws")
	press(m, tea.KeyEnter)
	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "DELETE", got[0].Method)
	require.Equal(t, "/project/shop/connection/"+connID, got[0].Path)
}

func TestActions_CheckConnectionOpensItsPage(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "connections")
	require.Contains(t, keysOf(m), "<c> Check")

	typ(m, "c")

	require.True(t, platform.has("/project/shop/connection/"+connID+"/check", "", ""))
	require.Contains(t, title(m), "Details(Connections/prod-aws)")
	require.Empty(t, platform.changes())
}

func TestActions_DeleteScheduleThatHasRunOffersPause(t *testing.T) {
	m, platform := startAppWith(t, "shop", func(f *fake) { f.failing["DELETE /project/shop/schedule/"+schedID] = 409 })
	goTo(m, "schedules")

	ctrlD(m)
	typ(m, "y")
	require.Len(t, platform.changes(), 1)
	require.Contains(t, footer(m), "has run")
	require.Contains(t, footer(m), "ause", "pause is offered")

	typ(m, "y")
	got := platform.changes()
	require.Len(t, got, 2)
	require.Equal(t, "PUT", got[1].Method)
	require.Contains(t, got[1].Body, `"status":"DISABLED"`)
}

func TestActions_RestoreOnlyWhenTheBackupCanBeRestored(t *testing.T) {
	t.Run("restorable: asks, then restores with defaults", func(t *testing.T) {
		m, platform := startApp(t, "shop")
		goTo(m, "backups")
		require.Contains(t, keysOf(m), "<r> Restore")

		typ(m, "r")
		require.Contains(t, footer(m), "Restore")
		require.Contains(t, footer(m), "advanced")
		typ(m, "y")

		got := platform.changes()
		require.Len(t, got, 1)
		require.Equal(t, "POST", got[0].Method)
		require.Equal(t, "/project/shop/backup/"+backupID+"/restore", got[0].Path)
		require.JSONEq(t, `{}`, got[0].Body)
	})
	t.Run("advanced fields are typed as key=value", func(t *testing.T) {
		m, platform := startApp(t, "shop")
		goTo(m, "backups")

		typ(m, "r")
		typ(m, "a")
		typ(m, "name=copy size_gb=5")
		press(m, tea.KeyEnter)

		got := platform.changes()
		require.Len(t, got, 1)
		require.JSONEq(t, `{"disk":{"name":"copy","size_gb":5}}`, got[0].Body)
	})
	t.Run("a field the API does not have sends nothing", func(t *testing.T) {
		m, platform := startApp(t, "shop")
		goTo(m, "backups")

		typ(m, "r")
		typ(m, "a")
		typ(m, "colour=red")
		press(m, tea.KeyEnter)

		require.Empty(t, platform.changes())
		require.Contains(t, footer(m), "colour")
	})
	t.Run("not restorable: nothing is offered and the reason is given", func(t *testing.T) {
		notRestorable := list(fmt.Sprintf(`{"id":%q,"backup_type":"db_snapshot","provider_resource_id":"db-1","provider_region":"eu-west-1","provider_kind":"aws","status":"AVAILABLE","restorable":false,"created_internally":true,"last_seen_at":"2026-12-26T00:00:00Z"}`, backupID))
		m, platform := startAppWith(t, "shop", withRoute("/project/p/backup", notRestorable))
		goTo(m, "backups")
		require.NotContains(t, keysOf(m), "<r> Restore")

		typ(m, "r")

		require.Contains(t, footer(m), "connection is down or not allowed")
		require.Empty(t, platform.changes())
	})
}

func TestActions_ReadOnlyShowsInTheHeaderAndStopsEveryChange(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "1")
	m, platform := startApp(t, "shop")
	require.Contains(t, header(m), "READ-ONLY")

	goTo(m, "schedules")
	require.Contains(t, keysOf(m), "<r> Run (read-only)")
	require.Contains(t, keysOf(m), "<e> Edit (read-only)")
	require.Contains(t, m.View().Content, faint.Render("<r>      Run (read-only)"), "greyed out")
	typ(m, "r")
	require.Contains(t, footer(m), "read-only")
	ctrlD(m)
	require.Contains(t, footer(m), "read-only")
	require.Empty(t, platform.changes())
}

func TestHeader_NoReadOnlyMarkByDefault(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "")
	m, _ := startApp(t, "shop")
	require.NotContains(t, header(m), "READ-ONLY")
}

func TestActions_HiddenWithoutThePermission(t *testing.T) {
	viewOnly := list(fmt.Sprintf(`{"account":{"id":%q,"name":"Jane","email":"jane@example.com","type":"USER","status":"ACTIVE"},"permissions_scope":[{"project_id":%q,"permissions":["project/view","project/manage"]}]}`, meID, shopID))
	m, platform := startAppWith(t, "shop", withRoute("/account", viewOnly))
	goTo(m, "schedules")
	require.NotContains(t, keysOf(m), "<r> Run")

	typ(m, "r")

	require.Contains(t, footer(m), "schedule/manage")
	require.Empty(t, platform.changes())
}

func TestActions_DeleteOfAPausedScheduleThatHasRunDoesNotResumeIt(t *testing.T) {
	paused := list(fmt.Sprintf(`{"id":%q,"name":"nightly","cron_expression":"0 2 * * *","status":"DISABLED","selector":{},"settings":{},"next_run":"2026-12-27T02:00:00Z"}`, schedID))
	m, platform := startAppWith(t, "shop", func(f *fake) {
		f.routes["/project/p/schedule"] = paused
		f.failing["DELETE /project/shop/schedule/"+schedID] = 409
	})
	goTo(m, "schedules")

	ctrlD(m)
	typ(m, "y")

	got := platform.changes()
	require.Len(t, got, 1, "only the refused delete was sent")
	require.Equal(t, "DELETE", got[0].Method)
	require.Contains(t, footer(m), "has run")
}

func ownAccount(kind, permissions string) string {
	return list(fmt.Sprintf(`{"account":{"id":%q,"name":"Jane","email":"jane@example.com","type":%q,"status":"ACTIVE"},"permissions_scope":[{"project_id":%q,"permissions":%s}]}`, meID, kind, shopID, permissions))
}

func TestForms_NewProjectAsksFieldByField(t *testing.T) {
	m, platform := startApp(t, "")
	require.Contains(t, keysOf(m), "<n> New")

	typ(m, "n")
	require.Contains(t, footer(m), "Name")
	press(m, tea.KeyEnter)
	require.Contains(t, footer(m), "Name", "a name is required: it asks again")
	require.Empty(t, platform.changes())

	typ(m, "Shop 2")
	press(m, tea.KeyEnter)
	require.Contains(t, footer(m), "Logo")
	typ(m, "https://example.com/l.png")
	press(m, tea.KeyEnter)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, "/project", got[0].Path)
	require.JSONEq(t, `{"name":"Shop 2","logo_url":"https://example.com/l.png"}`, got[0].Body)
	require.NotContains(t, footer(m), "Logo", "the form is closed")
}

func TestForms_EscCancelsAndSendsNothing(t *testing.T) {
	m, platform := startApp(t, "")
	typ(m, "n")
	typ(m, "Shop 2")

	press(m, tea.KeyEscape)

	require.Empty(t, platform.changes())
	require.NotContains(t, footer(m), "Name")
	require.Contains(t, title(m), "Projects")
}

func TestForms_NewProjectWarnsAServiceAccount(t *testing.T) {
	m, _ := startAppWith(t, "", withRoute("/account", ownAccount("SERVICE_ACCOUNT", `["project/view"]`)))
	typ(m, "n")
	require.Contains(t, footer(m), "only manager")

	m, _ = startApp(t, "")
	typ(m, "n")
	require.NotContains(t, footer(m), "only manager")
}

func TestForms_EditProjectOffersTheCurrentValues(t *testing.T) {
	m, platform := startApp(t, "")
	require.Contains(t, keysOf(m), "<e> Edit")

	typ(m, "e")
	require.Contains(t, footer(m), "Shop")
	answer(m, "Store")
	press(m, tea.KeyEnter)
	require.Contains(t, footer(m), `Edit project "Shop" (Store)?`)
	require.Empty(t, platform.changes(), "nothing is sent before the yes")
	typ(m, "y")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.Equal(t, "/project/shop", got[0].Path)
	require.JSONEq(t, `{"name":"Store"}`, got[0].Body)
}

func TestForms_InviteAMember(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "members")
	require.Contains(t, keysOf(m), "<n> Invite")

	typ(m, "n")
	answer(m, "new@example.com")
	require.Contains(t, frame(m), "Manage connections  (connection/manage)")
	pick(t, m, "connection/manage")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, "/project/shop/invite", got[0].Path)
	require.JSONEq(t, `{"email":"new@example.com","permissions":["project/view","connection/manage"]}`, got[0].Body)
}

func TestForms_InviteWithNoPermissionsSendsNothing(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "members")

	typ(m, "n")
	answer(m, "new@example.com")
	pick(t, m, "project/view")

	require.Empty(t, platform.changes())
	require.Contains(t, frame(m), "pick at least one")
}

func TestForms_SetThePermissionsOfAMember(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "members")

	typ(m, "e")
	require.Contains(t, footer(m), "project/manage", "the current permissions are offered")
	press(m, tea.KeyEnter)
	require.Contains(t, footer(m), "[y]es / [N]o")
	require.Empty(t, platform.changes(), "nothing is sent before the yes")
	typ(m, "y")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.Equal(t, "/project/shop/account/"+memberID, got[0].Path)
	require.JSONEq(t, `{"permissions":["project/view","project/manage","connection/manage","schedule/manage"]}`, got[0].Body)
}

func TestForms_SetThePermissionsToNothingSendsNothing(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "members")

	typ(m, "e")
	pick(t, m, "project/view", "project/manage", "connection/manage", "schedule/manage")

	require.Empty(t, platform.changes(), "an empty list is what removes a member, and that asks for the name")
	require.Contains(t, frame(m), "pick at least one")
}

func TestForms_RemoveAMemberAsksForTheName(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "members")
	require.Contains(t, keysOf(m), "<ctrl-d> Remove")

	ctrlD(m)
	require.Contains(t, footer(m), "Max")
	typ(m, "Ma")
	press(m, tea.KeyEnter)
	require.Empty(t, platform.changes(), "another name sends nothing")

	ctrlD(m)
	typ(m, "Max")
	press(m, tea.KeyEnter)
	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "/project/shop/account/"+memberID, got[0].Path)
	require.JSONEq(t, `{"permissions":[]}`, got[0].Body)
}

func TestForms_LeaveTheProject(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "members")
	require.Contains(t, keysOf(m), "<l> Leave")

	typ(m, "l")
	require.Contains(t, footer(m), "Leave")
	typ(m, "n")
	require.Empty(t, platform.changes())

	typ(m, "l")
	typ(m, "y")
	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "/project/shop/account/"+meID, got[0].Path)
	require.JSONEq(t, `{"permissions":[]}`, got[0].Body)
}

func TestForms_LeaveNeedsProjectManageAndSaysSo(t *testing.T) {
	m, platform := startAppWith(t, "shop", withRoute("/account", ownAccount("USER", `["project/view"]`)))
	goTo(m, "members")
	require.NotContains(t, keysOf(m), "<l> Leave")

	typ(m, "l")

	require.Contains(t, footer(m), "project/manage")
	require.Empty(t, platform.changes())
}

func TestForms_NewServiceAccountPicksProjectsAndPermissions(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "accounts")

	typ(m, "n")
	answer(m, "ci")
	require.Contains(t, frame(m), "Acme  (acme)")
	pick(t, m, "acme")
	pick(t, m, "schedule/manage")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "POST", got[0].Method)
	require.Equal(t, "/account", got[0].Path)
	require.JSONEq(t, `{"name":"ci","scope":[{"project_id":"`+shopID.String()+`","permissions":["project/view","schedule/manage"]},{"project_id":"`+acmeID+`","permissions":["project/view","schedule/manage"]}]}`, got[0].Body)
}

func TestForms_EditTheOwnProfileLeavesTheScopeAlone(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "accounts")

	typ(m, "e")
	require.Contains(t, footer(m), "Jane")
	press(m, tea.KeyEnter)
	require.Contains(t, footer(m), "jane@example.com")
	press(m, tea.KeyEnter)
	press(m, tea.KeyEnter)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "PUT", got[0].Method)
	require.Equal(t, "/account/"+meID, got[0].Path)
	require.JSONEq(t, `{"name":"Jane","email":"jane@example.com"}`, got[0].Body)
}

func TestForms_EditAServiceAccountScopeToNothingClearsTheProject(t *testing.T) {
	m, platform := startAppWith(t, "shop", withRoute("/account", ownAccount("SERVICE_ACCOUNT", `["project/view"]`)))
	goTo(m, "accounts")

	typ(m, "e")
	skip(m, 2)
	choose(t, m, "yes")
	enter(m)
	require.Contains(t, frame(m), "Pick none")
	pick(t, m, "project/view")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "/account/"+meID, got[0].Path)
	require.JSONEq(t, `{"name":"Jane","email":"jane@example.com","scope":[{"project_id":"`+shopID.String()+`","permissions":[]}]}`, got[0].Body)
}

func TestForms_NewTokenShowsTheKeyOnceAndCopiesIt(t *testing.T) {
	created := `{"data":[],"meta":{"total":0},"id":"66666666-6666-6666-6666-666666666667","account_id":"` + meID + `","name":"deploy","created_at":"2026-12-26T00:00:00Z","expire_at":"2027-01-31T00:00:00Z","masked_key":"tt_secret_key"}`
	m, platform := startAppWith(t, "shop", withRoute("/account/"+meID+"/token", created))
	goTo(m, "tokens")
	require.Contains(t, keysOf(m), "<n> New")

	typ(m, "n")
	answer(m, "deploy")
	require.Contains(t, frame(m), "In 90 days")
	choose(t, m, customDate)
	answer(m, "soon")
	require.Contains(t, frame(m), "write a date")
	answer(m, "2027-01-31")

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "/account/"+meID+"/token", got[0].Path)
	require.Contains(t, got[0].Body, `"name":"deploy"`)
	require.Contains(t, got[0].Body, `"expire_at":"2027-01-3`)
	require.Contains(t, frame(m), "tt_secret_key")
	require.Contains(t, keysOf(m), "<c> Copy")

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	require.NotNil(t, cmd, "copying sends the key to the clipboard")
	require.Contains(t, footer(m), "copied")

	press(m, tea.KeyEscape)
	require.NotContains(t, frame(m), "tt_secret_key", "the key is shown once")
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	require.Nil(t, cmd, "nothing is left to copy")
}

func TestForms_RevokeATokenAsksForTheName(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "tokens")
	require.Contains(t, keysOf(m), "<ctrl-d> Revoke")

	ctrlD(m)
	typ(m, "nope")
	press(m, tea.KeyEnter)
	require.Empty(t, platform.changes())

	ctrlD(m)
	typ(m, "ci")
	press(m, tea.KeyEnter)
	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "DELETE", got[0].Method)
	require.Equal(t, "/account/"+meID+"/token/66666666-6666-6666-6666-666666666666", got[0].Path)
}

func TestForms_ReadOnlyStopsNewAndEdit(t *testing.T) {
	t.Setenv("TRUSTATTIC_READONLY", "1")
	m, platform := startApp(t, "")
	require.Contains(t, keysOf(m), "<n> New (read-only)")

	typ(m, "n")
	require.Contains(t, footer(m), "read-only")
	typ(m, "e")
	require.Contains(t, footer(m), "read-only")
	require.Empty(t, platform.changes())
}

func TestForms_NewTokenGoesToTheAccountTheFilterShows(t *testing.T) {
	other := "12121212-1212-1212-1212-121212121212"
	m, platform := startAppWith(t, "shop", withRoute("/account/"+other+"/token", list()))
	goTo(m, "tokens")
	typ(m, "/account_id="+other)
	press(m, tea.KeyEnter)

	typ(m, "n")
	press(m, tea.KeyEnter)
	typ(m, "2027-01-31")
	press(m, tea.KeyEnter)

	got := platform.changes()
	require.Len(t, got, 1)
	require.Equal(t, "/account/"+other+"/token", got[0].Path)
}
