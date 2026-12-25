package action

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/trustattic/trustattic-cli/internal/cli"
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

// grants returns the permissions of the signed-in person in the project.
func grants(ctx context.Context, api client.ClientWithResponsesInterface, projectID uuid.UUID) ([]string, error) {
	person, err := OwnAccount(ctx, api)
	if err != nil {
		return nil, err
	}

	var granted []string
	for _, scope := range person.PermissionsScope {
		if scope.ProjectId == projectID {
			granted = append(granted, scope.Permissions...)
		}
	}
	return granted, nil
}

// OwnAccount returns the signed-in account: the one that has no owner among the
// accounts GET /account returns. A person gets themselves and their service
// accounts; a service account token gets only itself.
func OwnAccount(ctx context.Context, api client.ClientWithResponsesInterface) (client.AccountPermission, error) {
	resp, err := api.AccountGetWithResponse(ctx, &client.AccountGetParams{})
	if err != nil {
		return client.AccountPermission{}, fmt.Errorf("own account unknown: %w", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return client.AccountPermission{}, fmt.Errorf("own account unknown: %w", err)
	}
	if resp.JSON200 == nil {
		return client.AccountPermission{}, errors.New("own account unknown: the answer is not JSON")
	}

	own := slices.DeleteFunc(slices.Clone(resp.JSON200.Data), func(a client.AccountPermission) bool {
		return a.Account.OwnerId != nil && slices.ContainsFunc(resp.JSON200.Data, func(o client.AccountPermission) bool {
			return o.Account.Id == *a.Account.OwnerId
		})
	})
	if len(own) != 1 {
		return client.AccountPermission{}, fmt.Errorf("own account unknown: %d accounts could be yours, want 1", len(own))
	}
	return own[0], nil
}
