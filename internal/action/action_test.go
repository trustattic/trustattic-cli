package action_test

import (
	"slices"
	"sort"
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

	"AccountPost":          "v0.3: create a service account",
	"AccountPut":           "v0.3: update a service account",
	"AccountTokensPost":    "v0.3: create a token",
	"AccountTokensDelete":  "v0.3: revoke a token",
	"BackupRestorePut":     "v0.3: restore a backup",
	"CommonExternalTypes":  "v0.3: provider, region and type lists for the forms",
	"CommonPermissions":    "v0.3: permission names for the member screens",
	"ConnectionCheck":      "v0.3: check a connection",
	"ConnectionDelete":     "v0.3: delete a connection",
	"ConnectionKeylessGet": "v0.3: keyless setup values for the connection form",
	"ConnectionPost":       "v0.3: create a connection",
	"ConnectionPut":        "v0.3: update a connection",
	"ProjectAccountPut":    "v0.3: change a member's permissions",
	"ProjectInvitePost":    "v0.3: invite a member",
	"ProjectPost":          "v0.3: create a project",
	"ProjectPut":           "v0.3: update a project",
	"ScheduleDelete":       "v0.3: delete a schedule",
	"SchedulePost":         "v0.3: create a schedule",
	"SchedulePut":          "v0.3: update a schedule",
	"ScheduleRunPost":      "v0.3: run a schedule",

	"BackupCopyGet":   "v1.0: list the copies of a backup",
	"BackupCopyPost":  "v1.0: copy a backup",
	"NotificationGet": "v1.0: list notifications",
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

func TestActionsAreWellFormed(t *testing.T) {
	ids := map[string]bool{}
	for _, a := range action.All {
		require.NotEmpty(t, a.ID)
		require.False(t, ids[a.ID], "duplicate action %s", a.ID)
		ids[a.ID] = true

		require.NotEmpty(t, a.Operations, "action %s names no operation", a.ID)
		require.Contains(t, []string{"", action.ProjectView, action.ProjectManage}, a.Permission, "action %s", a.ID)
		require.Contains(t, []action.Confirm{action.ConfirmNone, action.ConfirmYes, action.ConfirmType}, a.Confirm, "action %s", a.ID)
	}
}
