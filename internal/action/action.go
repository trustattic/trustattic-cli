// Package action describes what the CLI can do. The commands and the app call
// the same actions, so permission and confirmation rules cannot differ.
package action

import "slices"

// Confirm is how much a person must confirm before an action runs.
type Confirm int

const (
	ConfirmNone Confirm = iota
	ConfirmYes
	ConfirmType
)

// Permissions of platform's access package, as `permissions_scope` returns them.
const (
	ProjectView      = "project/view"
	ProjectManage    = "project/manage"
	ConnectionManage = "connection/manage"
	ScheduleManage   = "schedule/manage"
)

// Action is one thing a person can do, and the platform operations it calls.
type Action struct {
	ID string
	// Operations are operation ids of spec/api.yaml.
	Operations []string
	// Permission is needed in the project; empty when the action needs none.
	Permission string
	Confirm    Confirm
	// Warning is shown before the action runs: what it costs or what it removes; empty when there is nothing to warn about.
	Warning string
	// ServiceWarning is shown before the action runs, only when the signed-in account is a service account.
	ServiceWarning string
}

// All is every action the CLI has. TestEveryOperationIsClaimedOrSkipped fails
// for an API operation that no action names and no skip entry explains.
var All = []Action{
	{ID: "account.list", Operations: []string{"AccountGet"}},
	{ID: "token.list", Operations: []string{"AccountTokensGet"}},
	{ID: "project.list", Operations: []string{"ProjectGet"}},
	{ID: "project.get", Operations: []string{"ProjectSlugGet"}, Permission: ProjectView},
	{ID: "member.list", Operations: []string{"ProjectAccountsGet"}, Permission: ProjectView},
	{ID: "overview.show", Operations: []string{"ConnectionGet", "ScheduleGet", "BackupGet", "NotificationGet"}, Permission: ProjectView},
	{ID: "connection.list", Operations: []string{"ConnectionGet"}, Permission: ProjectView},
	{ID: "connection.get", Operations: []string{"ConnectionGet"}, Permission: ProjectView},
	{ID: "connection.check", Operations: []string{"ConnectionCheck"}, Permission: ConnectionManage},
	{ID: "connection.create", Operations: []string{"ConnectionPost", "CommonExternalTypes"}, Permission: ConnectionManage, Confirm: ConfirmYes},
	{ID: "connection.update", Operations: []string{"ConnectionPut"}, Permission: ConnectionManage, Confirm: ConfirmYes},
	{ID: "connection.keyless", Operations: []string{"ConnectionKeylessGet"}, Permission: ConnectionManage},
	{ID: "connection.delete", Operations: []string{"ConnectionDelete"}, Permission: ConnectionManage, Confirm: ConfirmType,
		Warning: "Its resource, backup and restore records are removed from Trustattic, and nothing changes in the cloud account."},
	{ID: "resource.list", Operations: []string{"ResourceGet"}, Permission: ProjectView},
	{ID: "resource.get", Operations: []string{"ResourceGet"}, Permission: ProjectView},
	{ID: "schedule.list", Operations: []string{"ScheduleGet"}, Permission: ProjectView},
	{ID: "schedule.get", Operations: []string{"ScheduleGet"}, Permission: ProjectView},
	{ID: "schedule.history", Operations: []string{"ScheduleGetHistory"}, Permission: ProjectView},
	{ID: "schedule.run", Operations: []string{"ScheduleRunPost"}, Permission: ScheduleManage, Confirm: ConfirmYes,
		Warning: "This runs the schedule now. It creates backups in the customer's cloud account and costs money."},
	{ID: "schedule.create", Operations: []string{"SchedulePost"}, Permission: ScheduleManage, Confirm: ConfirmYes},
	{ID: "schedule.update", Operations: []string{"SchedulePut"}, Permission: ScheduleManage, Confirm: ConfirmYes},
	{ID: "schedule.pause", Operations: []string{"SchedulePut"}, Permission: ScheduleManage, Confirm: ConfirmYes},
	{ID: "schedule.resume", Operations: []string{"SchedulePut"}, Permission: ScheduleManage},
	{ID: "schedule.delete", Operations: []string{"ScheduleDelete"}, Permission: ScheduleManage, Confirm: ConfirmYes},
	{ID: "backup.list", Operations: []string{"BackupGet"}, Permission: ProjectView},
	{ID: "backup.get", Operations: []string{"BackupGet"}, Permission: ProjectView},
	{ID: "backup.restore", Operations: []string{"BackupRestorePut"}, Permission: ProjectManage, Confirm: ConfirmYes},
	{ID: "backup.copy", Operations: []string{"BackupCopyPost"}, Permission: ProjectManage, Confirm: ConfirmYes,
		Warning: "This writes backup data to a bucket of the customer and costs money."},
	{ID: "backup.hold", Operations: []string{"BackupHoldPut"}, Permission: ProjectManage, Confirm: ConfirmYes,
		Warning: "Retention keeps the backup until you release it, and its storage goes on costing money. It can still be deleted in the cloud account."},
	{ID: "backup.release", Operations: []string{"BackupHoldDelete"}, Permission: ProjectManage, Confirm: ConfirmYes,
		Warning: "Retention may delete the backup from its next run."},
	{ID: "copy.list", Operations: []string{"BackupCopyGet"}, Permission: ProjectView},
	{ID: "restore.list", Operations: []string{"RestoreGet"}, Permission: ProjectView},
	{ID: "restore.get", Operations: []string{"RestoreGet"}, Permission: ProjectView},
	{ID: "notification.list", Operations: []string{"NotificationGet"}, Permission: ProjectView},
	{ID: "activity.list", Operations: []string{"ActivityLogGet"}, Permission: ProjectManage},
	{ID: "project.create", Operations: []string{"ProjectPost"},
		ServiceWarning: "The service account you are signed in as becomes the only manager of the project."},
	// No permission: it is per project, and the projects screen can edit a project that is not open. The API answers 403.
	{ID: "project.update", Operations: []string{"ProjectPut"}, Confirm: ConfirmYes},
	{ID: "member.invite", Operations: []string{"ProjectInvitePost"}, Permission: ProjectManage},
	{ID: "member.set", Operations: []string{"ProjectAccountPut"}, Permission: ProjectManage, Confirm: ConfirmYes},
	{ID: "member.remove", Operations: []string{"ProjectAccountPut"}, Permission: ProjectManage, Confirm: ConfirmType,
		Warning: "The account loses access to the project."},
	// The API lets only a manager change memberships, the own one too.
	{ID: "member.leave", Operations: []string{"ProjectAccountPut"}, Permission: ProjectManage, Confirm: ConfirmYes,
		Warning: "You lose access to the project until a manager invites you again."},
	{ID: "account.create", Operations: []string{"AccountPost"}},
	{ID: "account.update", Operations: []string{"AccountPut"}},
	{ID: "token.create", Operations: []string{"AccountTokensPost"}},
	{ID: "token.revoke", Operations: []string{"AccountTokensDelete"}, Confirm: ConfirmType,
		Warning: "The token stops working at once and stays in the list as revoked."},
	{ID: "permission.list", Operations: []string{"CommonPermissions"}},
}

// Get returns the action with the id. An id that is not in All is a mistake in the code, so it panics.
func Get(id string) Action {
	i := slices.IndexFunc(All, func(a Action) bool { return a.ID == id })
	if i < 0 {
		panic("no action " + id)
	}
	return All[i]
}
