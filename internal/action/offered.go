package action

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// Offered returns the actions the signed-in person may run in the project. When
// the person or their permissions cannot be determined, it returns only the
// viewing actions and the reason.
func Offered(ctx context.Context, api client.ClientWithResponsesInterface, projectID uuid.UUID) ([]Action, string) {
	granted, err := grants(ctx, api, projectID)
	if err != nil {
		return slices.DeleteFunc(slices.Clone(All), func(a Action) bool {
			return a.Permission != "" && a.Permission != ProjectView
		}), err.Error()
	}
	return slices.DeleteFunc(slices.Clone(All), func(a Action) bool {
		return a.Permission != "" && !slices.Contains(granted, a.Permission)
	}), ""
}

// grants returns the permissions of the signed-in person in the project: the
// person is the only account of type USER that GET /account returns.
func grants(ctx context.Context, api client.ClientWithResponsesInterface, projectID uuid.UUID) ([]string, error) {
	person := client.USER
	resp, err := api.AccountGetWithResponse(ctx, &client.AccountGetParams{Type: &person})
	if err != nil {
		return nil, fmt.Errorf("own account unknown: %w", err)
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("own account unknown: request failed with status %d", resp.StatusCode())
	}

	users := slices.DeleteFunc(slices.Clone(resp.JSON200.Data), func(a client.AccountPermission) bool {
		return a.Account.Type != client.USER
	})
	if len(users) != 1 {
		return nil, fmt.Errorf("own account unknown: %d accounts of type USER, want 1", len(users))
	}

	var granted []string
	for _, scope := range users[0].PermissionsScope {
		if scope.ProjectId == projectID {
			granted = append(granted, scope.Permissions...)
		}
	}
	return granted, nil
}
