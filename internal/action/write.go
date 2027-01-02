package action

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

var (
	// ErrResultUnknown is returned for a write that timed out: the API may have done the work, and writes are never repeated by themselves.
	ErrResultUnknown = errors.New("the request timed out, so the result is unknown: look at the list before you try again")
	// ErrScheduleHasRun is returned when the API refuses to delete a schedule that has run.
	ErrScheduleHasRun = errors.New("the schedule has run before, so it cannot be deleted")
)

// failed wraps the error of a request that got no answer.
func failed(what string, err error) error {
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return fmt.Errorf("%s: %w", what, ErrResultUnknown)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// CheckConnection runs the connection's check and returns its report.
func CheckConnection(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) ([]byte, error) {
	resp, err := api.ConnectionCheckWithResponse(ctx, slug, id, &client.ConnectionCheckParams{})
	if err != nil {
		return nil, failed("check connection", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("check connection: %w", err)
	}
	return resp.Body, nil
}

// KeylessSetup returns the values that set up a keyless connection to the provider; the API answers 400 for a provider without keyless setup.
func KeylessSetup(ctx context.Context, api client.ClientWithResponsesInterface, slug, kind string) (client.ConnectionKeylessSetup, error) {
	resp, err := api.ConnectionKeylessGetWithResponse(ctx, slug, &client.ConnectionKeylessGetParams{ProviderKind: kind})
	if err != nil {
		return client.ConnectionKeylessSetup{}, failed("keyless setup", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return client.ConnectionKeylessSetup{}, fmt.Errorf("keyless setup: %w", err)
	}
	if resp.JSON200 == nil {
		return client.ConnectionKeylessSetup{}, errors.New("keyless setup: the answer is not JSON")
	}
	return *resp.JSON200, nil
}

// CreateConnection saves a new connection and returns it. The API answers before it contacts the provider: the status is pending.
func CreateConnection(ctx context.Context, api client.ClientWithResponsesInterface, slug string, body client.ConnectionPostJSONRequestBody) ([]byte, error) {
	resp, err := api.ConnectionPostWithResponse(ctx, slug, &client.ConnectionPostParams{}, body)
	if err != nil {
		return nil, failed("create connection", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("create connection: %w", err)
	}
	return resp.Body, nil
}

// UpdateConnection saves the name or the access data of a connection and returns it; what the body leaves out stays as it was.
func UpdateConnection(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, body client.ConnectionPutJSONRequestBody) ([]byte, error) {
	resp, err := api.ConnectionPutWithResponse(ctx, slug, id, &client.ConnectionPutParams{}, body)
	if err != nil {
		return nil, failed("update connection", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("update connection: %w", err)
	}
	return resp.Body, nil
}

// DeleteConnection removes the connection and its records from Trustattic.
func DeleteConnection(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) error {
	resp, err := api.ConnectionDeleteWithResponse(ctx, slug, id, &client.ConnectionDeleteParams{})
	if err != nil {
		return failed("delete connection", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return fmt.Errorf("delete connection: %w", err)
	}
	return nil
}

// RunSchedule runs the schedule now.
func RunSchedule(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) error {
	resp, err := api.ScheduleRunPostWithResponse(ctx, slug, id, &client.ScheduleRunPostParams{}, client.ScheduleRunPostJSONRequestBody{})
	if err != nil {
		return failed("run schedule", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return fmt.Errorf("run schedule: %w", err)
	}
	return nil
}

// readSchedule returns the schedule as the API gave it, without missing_connection_ids, which the CLI adds.
func readSchedule(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) (map[string]json.RawMessage, error) {
	all, err := ListAll(ctx, ScheduleFetch(api, slug, client.ScheduleGetParams{}))
	if err != nil {
		return nil, fmt.Errorf("read schedules: %w", err)
	}
	item, err := Find(all, id.String())
	if err != nil {
		return nil, fmt.Errorf("find schedule: %w", err)
	}
	var schedule map[string]json.RawMessage
	if err := json.Unmarshal(item, &schedule); err != nil {
		return nil, fmt.Errorf("parse schedule: %w", err)
	}
	delete(schedule, "missing_connection_ids")
	return schedule, nil
}

// putSchedule replaces the schedule with the body and returns the schedule the API answers with.
func putSchedule(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, body []byte) ([]byte, error) {
	resp, err := api.SchedulePutWithBodyWithResponse(ctx, slug, id, &client.SchedulePutParams{}, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, failed("update schedule", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("update schedule: %w", err)
	}
	return resp.Body, nil
}

// SetScheduleStatus sends the schedule back as the API gave it, with only its status changed, so fields the CLI does not know are kept.
func SetScheduleStatus(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, status client.ScheduleStatus) error {
	_, err := SetScheduleStatusBody(ctx, api, slug, id, status)
	return err
}

// SetScheduleStatusBody is SetScheduleStatus and returns the schedule body the API answers with.
func SetScheduleStatusBody(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, status client.ScheduleStatus) ([]byte, error) {
	schedule, err := readSchedule(ctx, api, slug, id)
	if err != nil {
		return nil, err
	}
	schedule["status"] = json.RawMessage(strconv.Quote(string(status)))
	body, err := json.Marshal(schedule)
	if err != nil {
		return nil, fmt.Errorf("encode schedule: %w", err)
	}
	return putSchedule(ctx, api, slug, id, body)
}

// DeleteSchedule deletes a schedule that has never run; the API answers 409 for one that has.
func DeleteSchedule(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) error {
	resp, err := api.ScheduleDeleteWithResponse(ctx, slug, id, &client.ScheduleDeleteParams{})
	if err != nil {
		return failed("delete schedule", err)
	}
	err = cli.CheckStatus(resp.StatusCode(), resp.Body)
	if apiErr, ok := errors.AsType[*cli.APIError](err); ok && apiErr.StatusCode == http.StatusConflict {
		return fmt.Errorf("delete schedule: %w (%w)", ErrScheduleHasRun, err)
	}
	if err != nil {
		return fmt.Errorf("delete schedule: %w", err)
	}
	return nil
}

// RestoreBackup restores the backup and returns the restore the API made.
func RestoreBackup(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, body client.BackupRestorePutJSONRequestBody) ([]byte, error) {
	resp, err := api.BackupRestorePutWithResponse(ctx, slug, id, &client.BackupRestorePutParams{}, body)
	if err != nil {
		return nil, failed("restore backup", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("restore backup: %w", err)
	}
	return resp.Body, nil
}

// CopyBackup copies the backup to the bucket and returns the copy the API made.
func CopyBackup(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, bucket string) ([]byte, error) {
	resp, err := api.BackupCopyPostWithResponse(ctx, slug, id, &client.BackupCopyPostParams{}, client.BackupCopyPostJSONRequestBody{Bucket: &bucket})
	if err != nil {
		return nil, failed("copy backup", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("copy backup: %w", err)
	}
	return resp.Body, nil
}

// HoldBackup keeps the backup from retention and returns it; holding a held backup changes only its reason.
func HoldBackup(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, reason string) ([]byte, error) {
	var body client.BackupHoldPutJSONRequestBody
	if reason != "" {
		body.Reason = &reason
	}
	resp, err := api.BackupHoldPutWithResponse(ctx, slug, id, &client.BackupHoldPutParams{}, body)
	if err != nil {
		return nil, failed("hold backup", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("hold backup: %w", err)
	}
	return resp.Body, nil
}

// ReleaseBackup ends the hold of the backup and returns it.
func ReleaseBackup(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) ([]byte, error) {
	resp, err := api.BackupHoldDeleteWithResponse(ctx, slug, id, &client.BackupHoldDeleteParams{})
	if err != nil {
		return nil, failed("release backup", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("release backup: %w", err)
	}
	return resp.Body, nil
}

// RestoreBody is the optional fields of a restore, written as `field=value` with the API's own names: disk fields (name, zone, volume_type, kms_key_id, size_gb, iops, throughput_mibps) or the database field (network_ref), not both.
func RestoreBody(pairs []string) (client.BackupRestorePutJSONRequestBody, error) {
	var disk client.BackupDiskRestoreRequest
	var database client.BackupDatabaseRestoreRequest
	var isDisk, isDatabase bool
	for _, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok {
			return client.BackupRestorePutJSONRequestBody{}, fmt.Errorf("%w: %q is not field=value", cli.ErrUsage, pair)
		}
		switch key {
		case "name":
			disk.Name, isDisk = &value, true
		case "zone":
			disk.Zone, isDisk = &value, true
		case "volume_type":
			disk.VolumeType, isDisk = &value, true
		case "kms_key_id":
			disk.KmsKeyId, isDisk = &value, true
		case "size_gb", "iops", "throughput_mibps":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return client.BackupRestorePutJSONRequestBody{}, fmt.Errorf("%w: %s: %w", cli.ErrUsage, key, err)
			}
			switch key {
			case "size_gb":
				disk.SizeGb = &n
			case "iops":
				disk.Iops = &n
			default:
				disk.ThroughputMibps = &n
			}
			isDisk = true
		case "network_ref":
			database.NetworkRef, isDatabase = &value, true
		default:
			return client.BackupRestorePutJSONRequestBody{}, fmt.Errorf("%w: restore has no field %q", cli.ErrUsage, key)
		}
	}

	var body client.BackupRestorePutJSONRequestBody
	if isDisk && isDatabase {
		return body, fmt.Errorf("%w: disk fields and network_ref cannot be given together", cli.ErrUsage)
	}
	if isDisk {
		body.Disk = &disk
	}
	if isDatabase {
		body.Database = &database
	}
	return body, nil
}

// NotRestorable is why a backup, as the API returned it, cannot be restored; empty when it can.
func NotRestorable(backup map[string]any) string {
	switch status, _ := backup["status"].(string); {
	case status == "FAILED":
		return "The backup failed"
	case status == "DELETED":
		return "The backup was deleted"
	case status == "MISSING":
		return "The backup is missing in the cloud"
	case status != "AVAILABLE":
		return "The backup isn't ready yet"
	case backup["restorable"] == true:
		return ""
	}
	if seen, _ := backup["last_seen_at"].(string); backup["created_internally"] == true && seen == "" {
		return "No scan has checked this backup for restore yet"
	}
	return "The connection is down or not allowed to restore this backup"
}

// Optional is nil for an empty answer, so a field left blank is not sent.
func Optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// CreateProject creates a project and returns it; its creator becomes its manager.
func CreateProject(ctx context.Context, api client.ClientWithResponsesInterface, input client.ProjectInput) ([]byte, error) {
	resp, err := api.ProjectPostWithResponse(ctx, &client.ProjectPostParams{}, input)
	if err != nil {
		return nil, failed("create project", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("create project: %w", err)
	}
	return resp.Body, nil
}

// UpdateProject changes the fields of the input that are set and returns the project.
func UpdateProject(ctx context.Context, api client.ClientWithResponsesInterface, slug string, input client.ProjectInput) ([]byte, error) {
	resp, err := api.ProjectPutWithResponse(ctx, slug, &client.ProjectPutParams{}, input)
	if err != nil {
		return nil, failed("update project", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("update project: %w", err)
	}
	return resp.Body, nil
}

// InviteMember invites the email to the project with the permissions.
func InviteMember(ctx context.Context, api client.ClientWithResponsesInterface, slug, email string, permissions []string) ([]byte, error) {
	resp, err := api.ProjectInvitePostWithResponse(ctx, slug, &client.ProjectInvitePostParams{}, client.ProjectInviteInput{Email: openapi_types.Email(email), Permissions: permissions})
	if err != nil {
		return nil, failed("invite member", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("invite member: %w", err)
	}
	return resp.Body, nil
}

// SetMemberPermissions replaces the permissions of a member in the project.
func SetMemberPermissions(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, permissions []string) ([]byte, error) {
	resp, err := api.ProjectAccountPutWithResponse(ctx, slug, id, &client.ProjectAccountPutParams{}, client.ProjectAccountPermissionsInput{Permissions: permissions})
	if err != nil {
		return nil, failed("set permissions", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("set permissions: %w", err)
	}
	return resp.Body, nil
}

// RemoveMember takes the account out of the project: the API reads an empty permission set as no membership. The own account leaves the same way.
func RemoveMember(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) error {
	_, err := SetMemberPermissions(ctx, api, slug, id, []string{})
	return err
}

// parseScope reads `slug=permission,permission` entries into permissions per project; an entry with no permissions clears the account's access to that project.
func parseScope(ctx context.Context, api client.ClientWithResponsesInterface, entries []string) (client.PermissionsScopes, error) {
	scope := client.PermissionsScopes{}
	for _, entry := range entries {
		slug, permissions, ok := strings.Cut(entry, "=")
		if !ok || slug == "" {
			return nil, fmt.Errorf("%w: %q is not slug=permission,permission", cli.ErrUsage, entry)
		}
		resp, err := api.ProjectSlugGetWithResponse(ctx, slug, &client.ProjectSlugGetParams{})
		if err != nil {
			return nil, fmt.Errorf("find project %s: %w", slug, err)
		}
		if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
			return nil, fmt.Errorf("find project %s: %w", slug, err)
		}
		if resp.JSON200 == nil {
			return nil, fmt.Errorf("find project %s: the answer is not JSON", slug)
		}
		scope = append(scope, client.PermissionsScope{
			ProjectId:   resp.JSON200.Id,
			Permissions: append([]string{}, strings.FieldsFunc(permissions, func(r rune) bool { return r == ',' })...),
		})
	}
	return scope, nil
}

// AccountInput is the body of an account create or update: the fields that are given, with the scope entries resolved to project ids.
func AccountInput(ctx context.Context, api client.ClientWithResponsesInterface, name, email string, scopes []string) (client.AccountInput, error) {
	input := client.AccountInput{Name: Optional(name)}
	if email != "" {
		address := openapi_types.Email(email)
		input.Email = &address
	}
	if len(scopes) > 0 {
		scope, err := parseScope(ctx, api, scopes)
		if err != nil {
			return client.AccountInput{}, err
		}
		input.Scope = &scope
	}
	return input, nil
}

// CreateAccount creates a service account and returns it.
func CreateAccount(ctx context.Context, api client.ClientWithResponsesInterface, input client.AccountInput) ([]byte, error) {
	resp, err := api.AccountPostWithResponse(ctx, &client.AccountPostParams{}, input)
	if err != nil {
		return nil, failed("create account", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("create account: %w", err)
	}
	return resp.Body, nil
}

// UpdateAccount changes the fields of the input that are set, on the own account or on a service account the person owns.
func UpdateAccount(ctx context.Context, api client.ClientWithResponsesInterface, id uuid.UUID, input client.AccountInput) ([]byte, error) {
	resp, err := api.AccountPutWithResponse(ctx, id, &client.AccountPutParams{}, input)
	if err != nil {
		return nil, failed("update account", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("update account: %w", err)
	}
	return resp.Body, nil
}

// ParseExpiry reads the moment a token stops working: RFC 3339, or a date, which is its start in the local time zone.
func ParseExpiry(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	t, err := time.ParseInLocation(time.DateOnly, s, time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: expiry %q is neither a time like 2027-01-31T00:00:00Z nor a date like 2027-01-31", cli.ErrUsage, s)
	}
	return t, nil
}

// CreateToken creates a token for the account. The answer holds the key, which the API returns only now.
func CreateToken(ctx context.Context, api client.ClientWithResponsesInterface, accountID uuid.UUID, name *string, expireAt time.Time) ([]byte, error) {
	resp, err := api.AccountTokensPostWithResponse(ctx, accountID, &client.AccountTokensPostParams{}, client.TokensInput{Name: name, ExpireAt: expireAt})
	if err != nil {
		return nil, failed("create token", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("create token: %w", err)
	}
	return resp.Body, nil
}

// RevokeToken stops the token at once; it stays in the list with its revoke time.
func RevokeToken(ctx context.Context, api client.ClientWithResponsesInterface, accountID, tokenID uuid.UUID) error {
	resp, err := api.AccountTokensDeleteWithResponse(ctx, accountID, tokenID, &client.AccountTokensDeleteParams{})
	if err != nil {
		return failed("revoke token", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	return nil
}
