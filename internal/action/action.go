// Package action describes what the CLI can do. The commands and the app call
// the same actions, so permission and confirmation rules cannot differ.
package action

// Confirm is how much a person must confirm before an action runs.
type Confirm int

const (
	ConfirmNone Confirm = iota
	ConfirmYes
	ConfirmType
)

// Permissions of platform's access package, as `permissions_scope` returns them.
const (
	ProjectView   = "project/view"
	ProjectManage = "project/manage"
)

// Action is one thing a person can do, and the platform operations it calls.
type Action struct {
	ID string
	// Operations are operation ids of spec/api.yaml.
	Operations []string
	// Permission is needed in the project; empty when the action needs none.
	Permission string
	Confirm    Confirm
	// Cost is the warning shown before the action runs; empty when it costs nothing.
	Cost string
}

// All is every action the CLI has. TestEveryOperationIsClaimedOrSkipped fails
// for an API operation that no action names and no skip entry explains.
var All = []Action{
	{ID: "account.list", Operations: []string{"AccountGet"}},
	{ID: "token.list", Operations: []string{"AccountTokensGet"}},
	{ID: "project.list", Operations: []string{"ProjectGet"}},
	{ID: "project.get", Operations: []string{"ProjectSlugGet"}, Permission: ProjectView},
	{ID: "member.list", Operations: []string{"ProjectAccountsGet"}, Permission: ProjectView},
	{ID: "connection.list", Operations: []string{"ConnectionGet"}, Permission: ProjectView},
	{ID: "connection.get", Operations: []string{"ConnectionGet"}, Permission: ProjectView},
	{ID: "resource.list", Operations: []string{"ResourceGet"}, Permission: ProjectView},
	{ID: "resource.get", Operations: []string{"ResourceGet"}, Permission: ProjectView},
	{ID: "schedule.list", Operations: []string{"ScheduleGet"}, Permission: ProjectView},
	{ID: "schedule.get", Operations: []string{"ScheduleGet"}, Permission: ProjectView},
	{ID: "schedule.history", Operations: []string{"ScheduleGetHistory"}, Permission: ProjectView},
	{ID: "backup.list", Operations: []string{"BackupGet"}, Permission: ProjectView},
	{ID: "backup.get", Operations: []string{"BackupGet"}, Permission: ProjectView},
	{ID: "restore.list", Operations: []string{"RestoreGet"}, Permission: ProjectView},
	{ID: "restore.get", Operations: []string{"BackupRestoreGet"}, Permission: ProjectView},
	{ID: "activity.list", Operations: []string{"ActivityLogGet"}, Permission: ProjectManage},
}
