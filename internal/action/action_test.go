package action_test

import (
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/action"
)

// skipped lists the operations no action claims, each with the reason and,
// when it is only not built yet, the release that builds it. Remove an entry
// in the unit that adds its action.
var skipped = map[string]string{
	"CommonHealthcheck": "never: a probe for monitoring, not something a person does",
	"AccountPutObtain":  "never: the UI server's own sign-in call",
	"BackupRestoreGet":  "never: restore get reads the restore list, this call also needs the backup id",
}

func specOperations(t *testing.T) []string {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../spec/api.yaml")
	require.NoError(t, err)

	var ids []string
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			ids = append(ids, op.OperationID)
		}
	}
	sort.Strings(ids)
	return ids
}

func TestEveryOperationIsClaimedOrSkipped(t *testing.T) {
	spec := specOperations(t)

	claimed := map[string]bool{}
	for _, a := range action.All {
		for _, op := range a.Operations {
			claimed[op] = true
		}
	}

	var unhandled, both, stale []string
	for _, id := range spec {
		_, isSkipped := skipped[id]
		switch {
		case !claimed[id] && !isSkipped:
			unhandled = append(unhandled, id)
		case claimed[id] && isSkipped:
			both = append(both, id)
		}
	}
	for id := range claimed {
		if !slices.Contains(spec, id) {
			stale = append(stale, id)
		}
	}
	for id, reason := range skipped {
		require.NotEmpty(t, reason, "skip entry %s needs a reason", id)
		if !slices.Contains(spec, id) {
			stale = append(stale, id)
		}
	}

	require.Empty(t, unhandled, "operations no action claims and no skip entry explains: add an action or a skip entry")
	require.Empty(t, both, "operations that are both claimed and skipped: remove the skip entry")
	require.Empty(t, stale, "operations that are not in spec/api.yaml: remove them")
}

func TestNoSkipWaitsForARelease(t *testing.T) {
	for id, reason := range skipped {
		require.True(t, strings.HasPrefix(reason, "never:"), "skip entry %s waits for a release: build its action or skip it for good with a reason", id)
	}
}

func TestActionsAreWellFormed(t *testing.T) {
	ids := map[string]bool{}
	for _, a := range action.All {
		require.NotEmpty(t, a.ID)
		require.False(t, ids[a.ID], "duplicate action %s", a.ID)
		ids[a.ID] = true

		require.NotEmpty(t, a.Operations, "action %s names no operation", a.ID)
		require.Contains(t, []string{"", action.ProjectView, action.ProjectManage, "connection/manage", "schedule/manage"}, a.Permission, "action %s", a.ID)
		require.Contains(t, []action.Confirm{action.ConfirmNone, action.ConfirmYes, action.ConfirmType}, a.Confirm, "action %s", a.ID)
	}
}

func TestWriteActions_ConfirmationAsDesigned(t *testing.T) {
	for id, want := range map[string]struct {
		confirm    action.Confirm
		permission string
	}{
		"connection.check":   {action.ConfirmNone, "connection/manage"},
		"connection.delete":  {action.ConfirmType, "connection/manage"},
		"connection.create":  {action.ConfirmYes, "connection/manage"},
		"connection.update":  {action.ConfirmYes, "connection/manage"},
		"connection.keyless": {action.ConfirmNone, "connection/manage"},
		"schedule.run":       {action.ConfirmYes, "schedule/manage"},
		"schedule.pause":     {action.ConfirmYes, "schedule/manage"},
		"schedule.resume":    {action.ConfirmNone, "schedule/manage"},
		"schedule.delete":    {action.ConfirmYes, "schedule/manage"},
		"schedule.create":    {action.ConfirmYes, "schedule/manage"},
		"schedule.update":    {action.ConfirmYes, "schedule/manage"},
		"backup.restore":     {action.ConfirmYes, action.ProjectManage},
		"backup.hold":        {action.ConfirmYes, action.ProjectManage},
		"project.create":     {action.ConfirmNone, ""},
		"project.update":     {action.ConfirmYes, ""},
		"member.invite":      {action.ConfirmNone, action.ProjectManage},
		"member.set":         {action.ConfirmYes, action.ProjectManage},
		"member.remove":      {action.ConfirmType, action.ProjectManage},
		"member.leave":       {action.ConfirmYes, action.ProjectManage},
		"account.create":     {action.ConfirmNone, ""},
		"account.update":     {action.ConfirmNone, ""},
		"token.create":       {action.ConfirmNone, ""},
		"token.revoke":       {action.ConfirmType, ""},
		"permission.list":    {action.ConfirmNone, ""},
	} {
		i := slices.IndexFunc(action.All, func(a action.Action) bool { return a.ID == id })
		require.GreaterOrEqual(t, i, 0, "no action %s", id)
		require.Equal(t, want.confirm, action.All[i].Confirm, id)
		require.Equal(t, want.permission, action.All[i].Permission, id)
	}
}
