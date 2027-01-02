package commands_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/trustattic/trustattic-cli/internal/cli"
)

// accountDoc is an account as GET /account returns it, with no grants.
func accountDoc(id, name, kind string) string {
	return fmt.Sprintf(`{"account":{"id":%q,"name":%q,"email":"%s@example.com","type":%q,"status":"ACTIVE","created_at":"2026-12-01T00:00:00Z"},"permissions_scope":[]}`, id, name, strings.ToLower(name), kind)
}

func TestProjectCreate_SendsNameAndLogo(t *testing.T) {
	calls := writable(t, map[string]answer{
		"GET /account":  {200, envelope(accountDoc(id4, "Jane", "USER"))},
		"POST /project": {201, `{"id":"` + id1 + `","slug":"shop","name":"Shop","logo_url":"","active":true}`},
	})

	out, errOut, err := run(t, context.Background(), noTerminal(t), "project", "create", "Shop", "--logo-url", "https://example.com/l.png", "-o", "json")

	require.NoError(t, err)
	got := changes(*calls)
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"Shop","logo_url":"https://example.com/l.png"}`, got[0].Body)
	require.Contains(t, out, `"slug": "shop"`)
	require.NotContains(t, errOut, "only manager")
}

func TestProjectCreate_WithoutLogoSendsOnlyTheName(t *testing.T) {
	calls := writable(t, map[string]answer{
		"GET /account":  {200, envelope(accountDoc(id4, "Jane", "USER"))},
		"POST /project": {201, `{}`},
	})

	_, err := execute(t, "project", "create", "Shop")

	require.NoError(t, err)
	require.JSONEq(t, `{"name":"Shop"}`, changes(*calls)[0].Body)
}

func TestProjectCreate_WarnsAServiceAccountItBecomesTheOnlyManager(t *testing.T) {
	calls := writable(t, map[string]answer{
		"GET /account":  {200, envelope(accountDoc(id4, "ci", "SERVICE_ACCOUNT"))},
		"POST /project": {201, `{}`},
	})

	_, errOut, err := run(t, context.Background(), noTerminal(t), "project", "create", "Shop")

	require.NoError(t, err)
	require.Contains(t, errOut, "only manager")
	require.Len(t, changes(*calls), 1, "a warning does not stop the request")
}

func TestProjectUpdate_SendsOnlyWhatIsGiven(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		body string
	}{
		"the name": {[]string{"--name", "Acme 2"}, `{"name":"Acme 2"}`},
		"the logo": {[]string{"--logo-url", "https://example.com/a.png"}, `{"logo_url":"https://example.com/a.png"}`},
		"both":     {[]string{"--name", "Acme 2", "--logo-url", "https://example.com/a.png"}, `{"name":"Acme 2","logo_url":"https://example.com/a.png"}`},
	} {
		t.Run(name, func(t *testing.T) {
			calls := writable(t, map[string]answer{"PUT /project/acme": {202, `{}`}})
			args := append([]string{"project", "update", "acme", "--yes"}, tc.args...)

			_, err := execute(t, args...)

			require.NoError(t, err)
			require.JSONEq(t, tc.body, changes(*calls)[0].Body)
		})
	}
}

func TestProjectUpdateAndMemberSet_AskFirst(t *testing.T) {
	for question, args := range map[string][]string{
		"Update project acme?":                       {"project", "update", "acme", "--name", "Acme 2"},
		"Replace permissions of member " + id2 + "?": {"member", "set", id2, "--permission", "project/view", "--project", "acme"},
	} {
		t.Run(question, func(t *testing.T) {
			calls := writable(t, map[string]answer{})

			_, _, err := run(t, context.Background(), noTerminal(t), args...)
			require.Equal(t, 2, cli.ExitCode(err))
			require.Contains(t, err.Error(), "--yes")

			_, errOut, err := run(t, context.Background(), strings.NewReader("n\n"), args...)
			require.Equal(t, 2, cli.ExitCode(err))
			require.Contains(t, errOut, question)
			require.Empty(t, changes(*calls))
		})
	}
}

func TestProjectUpdate_NeedsSomethingToChange(t *testing.T) {
	calls := writable(t, map[string]answer{})

	_, err := execute(t, "project", "update", "acme")

	require.Equal(t, 2, cli.ExitCode(err))
	require.Empty(t, *calls)
}

func TestMemberInvite_SendsEmailAndPermissions(t *testing.T) {
	calls := writable(t, map[string]answer{"POST /project/acme/invite": {201, accountDoc(id2, "Max", "USER")}})

	_, err := execute(t, "member", "invite", "max@example.com", "--permission", "project/view", "--permission", "connection/manage", "--project", "acme")

	require.NoError(t, err)
	got := changes(*calls)
	require.Len(t, got, 1)
	require.JSONEq(t, `{"email":"max@example.com","permissions":["project/view","connection/manage"]}`, got[0].Body)
}

func TestMemberInvite_NeedsAPermission(t *testing.T) {
	calls := writable(t, map[string]answer{})

	_, err := execute(t, "member", "invite", "max@example.com", "--project", "acme")

	require.Equal(t, 2, cli.ExitCode(err))
	require.Empty(t, *calls)
}

func TestMemberSet_ReplacesThePermissions(t *testing.T) {
	calls := writable(t, map[string]answer{"PUT /project/acme/account/" + id2: {200, accountDoc(id2, "Max", "USER")}})

	_, err := execute(t, "member", "set", id2, "--permission", "project/view", "--project", "acme", "--yes")

	require.NoError(t, err)
	got := changes(*calls)
	require.Len(t, got, 1)
	require.JSONEq(t, `{"permissions":["project/view"]}`, got[0].Body)
}

func TestMemberRemove_TypeTheName(t *testing.T) {
	routes := map[string]answer{
		"GET /project/acme/accounts":       {200, envelope(accountDoc(id3, "Ann", "USER"), accountDoc(id2, "Max", "USER"))},
		"PUT /project/acme/account/" + id2: {200, `{"account":{"id":"` + id2 + `"},"permissions_scope":[]}`},
	}
	args := []string{"member", "remove", id2, "--project", "acme"}

	t.Run("the right name removes the member with an empty permission set", func(t *testing.T) {
		calls := writable(t, routes)
		_, errOut, err := run(t, context.Background(), strings.NewReader("Max\n"), args...)
		require.NoError(t, err)
		got := changes(*calls)
		require.Len(t, got, 1)
		require.JSONEq(t, `{"permissions":[]}`, got[0].Body)
		require.Contains(t, errOut, "Max")
	})
	t.Run("another name sends nothing", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), strings.NewReader("Ann\n"), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
	t.Run("--yes confirms by itself, a script without it exits 2", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
		_, _, err = run(t, context.Background(), noTerminal(t), append(args, "--yes")...)
		require.NoError(t, err)
		require.Len(t, changes(*calls), 1)
	})
	t.Run("an account that is not a member is not found", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), "member", "remove", id4, "--project", "acme", "--yes")
		require.Error(t, err)
		require.Empty(t, changes(*calls))
	})
}

func TestMemberLeave_RemovesTheOwnAccount(t *testing.T) {
	routes := map[string]answer{
		"GET /account":                     {200, envelope(accountDoc(id4, "Jane", "USER"))},
		"PUT /project/acme/account/" + id4: {200, `{"account":{"id":"` + id4 + `"},"permissions_scope":[]}`},
	}
	args := []string{"member", "leave", "--project", "acme"}

	t.Run("yes at the prompt", func(t *testing.T) {
		calls := writable(t, routes)
		_, errOut, err := run(t, context.Background(), strings.NewReader("y\n"), args...)
		require.NoError(t, err)
		got := changes(*calls)
		require.Len(t, got, 1)
		require.JSONEq(t, `{"permissions":[]}`, got[0].Body)
		require.Contains(t, errOut, `"acme"`)
	})
	t.Run("a script without --yes exits 2", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
	t.Run("without project/manage the API says why", func(t *testing.T) {
		calls := writable(t, map[string]answer{
			"GET /account":                     routes["GET /account"],
			"PUT /project/acme/account/" + id4: {403, `{"message":"project/manage is required"}`},
		})
		_, _, err := run(t, context.Background(), noTerminal(t), append(args, "--yes")...)
		require.Equal(t, 4, cli.ExitCode(err))
		require.Contains(t, err.Error(), "project/manage is required")
		require.Len(t, changes(*calls), 1)
	})
}

func TestAccountCreate_ResolvesProjectSlugsToIDs(t *testing.T) {
	calls := writable(t, map[string]answer{
		"GET /project/acme": {200, `{"id":"` + id1 + `","slug":"acme","name":"Acme","active":true}`},
		"GET /project/shop": {200, `{"id":"` + id2 + `","slug":"shop","name":"Shop","active":true}`},
		"POST /account":     {201, `{"id":"` + id3 + `","name":"ci","type":"SERVICE_ACCOUNT"}`},
	})

	_, err := execute(t, "account", "create", "ci", "--scope", "acme=project/view,schedule/manage", "--scope", "shop=project/view")

	require.NoError(t, err)
	got := changes(*calls)
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"ci","scope":[{"project_id":"`+id1+`","permissions":["project/view","schedule/manage"]},{"project_id":"`+id2+`","permissions":["project/view"]}]}`, got[0].Body)
}

func TestAccountCreate_NeedsAScope(t *testing.T) {
	calls := writable(t, map[string]answer{})

	_, err := execute(t, "account", "create", "ci")

	require.Equal(t, 2, cli.ExitCode(err))
	require.Empty(t, *calls)
}

func TestAccountCreate_ScopeMustBeSlugEqualsPermissions(t *testing.T) {
	calls := writable(t, map[string]answer{})

	_, err := execute(t, "account", "create", "ci", "--scope", "acme")

	require.Equal(t, 2, cli.ExitCode(err))
	require.Empty(t, *calls)
}

func TestAccountUpdate(t *testing.T) {
	t.Run("your own profile by default", func(t *testing.T) {
		calls := writable(t, map[string]answer{
			"GET /account":        {200, envelope(accountDoc(id4, "Jane", "USER"), strings.Replace(accountDoc(id3, "ci", "SERVICE_ACCOUNT"), `"name":"ci"`, `"name":"ci","owner_id":"`+id4+`"`, 1))},
			"PUT /account/" + id4: {202, `{}`},
		})

		_, err := execute(t, "account", "update", "--name", "Jane D", "--email", "jane@example.org")

		require.NoError(t, err)
		got := changes(*calls)
		require.Len(t, got, 1)
		require.JSONEq(t, `{"name":"Jane D","email":"jane@example.org"}`, got[0].Body)
	})
	t.Run("a service account with its permissions in a project", func(t *testing.T) {
		calls := writable(t, map[string]answer{
			"GET /project/acme":   {200, `{"id":"` + id1 + `","slug":"acme","name":"Acme","active":true}`},
			"PUT /account/" + id3: {202, `{}`},
		})

		_, err := execute(t, "account", "update", id3, "--scope", "acme=project/view")

		require.NoError(t, err)
		require.JSONEq(t, `{"scope":[{"project_id":"`+id1+`","permissions":["project/view"]}]}`, changes(*calls)[0].Body)
	})
	t.Run("a scope with no permissions clears the project", func(t *testing.T) {
		calls := writable(t, map[string]answer{
			"GET /project/acme":   {200, `{"id":"` + id1 + `","slug":"acme","name":"Acme","active":true}`},
			"PUT /account/" + id3: {202, `{}`},
		})

		_, err := execute(t, "account", "update", id3, "--scope", "acme=")

		require.NoError(t, err)
		require.JSONEq(t, `{"scope":[{"project_id":"`+id1+`","permissions":[]}]}`, changes(*calls)[0].Body)
	})
	t.Run("nothing to change", func(t *testing.T) {
		calls := writable(t, map[string]answer{})

		_, err := execute(t, "account", "update", id3)

		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, *calls)
	})
}

func TestTokenCreate_ShowsTheKey(t *testing.T) {
	calls := writable(t, map[string]answer{
		"GET /account":                    {200, envelope(accountDoc(id4, "Jane", "USER"))},
		"POST /account/" + id4 + "/token": {201, `{"id":"` + id1 + `","account_id":"` + id4 + `","name":"ci","created_at":"2026-12-26T00:00:00Z","expire_at":"2027-01-31T00:00:00Z","masked_key":"tt_secret"}`},
	})

	out, err := execute(t, "token", "create", "--name", "ci", "--expire-at", "2027-01-31T00:00:00Z", "-o", "json")

	require.NoError(t, err)
	require.Contains(t, out, "tt_secret")
	got := changes(*calls)
	require.Len(t, got, 1)
	require.JSONEq(t, `{"name":"ci","expire_at":"2027-01-31T00:00:00Z"}`, got[0].Body)
}

func TestTokenCreate_OfAnotherAccountAndADateOnly(t *testing.T) {
	calls := writable(t, map[string]answer{"POST /account/" + id3 + "/token": {201, `{}`}})

	_, err := execute(t, "token", "create", "--account-id", id3, "--expire-at", "2027-01-31")

	require.NoError(t, err)
	got := changes(*calls)
	require.Len(t, got, 1)
	require.Regexp(t, `^\{"expire_at":"2027-01-3[01]T`, got[0].Body, "the name is left out, and the date is a time")
}

func TestTokenCreate_NeedsAnExpiry(t *testing.T) {
	calls := writable(t, map[string]answer{})

	_, err := execute(t, "token", "create", "--account-id", id3)
	require.Equal(t, 2, cli.ExitCode(err))
	_, err = execute(t, "token", "create", "--account-id", id3, "--expire-at", "next week")
	require.Equal(t, 2, cli.ExitCode(err))
	require.Empty(t, *calls)
}

func TestTokenRevoke_TypeTheName(t *testing.T) {
	routes := map[string]answer{
		"GET /account":                             {200, envelope(accountDoc(id4, "Jane", "USER"))},
		"GET /account/" + id4 + "/token":           {200, envelope(`{"id":"` + id1 + `","account_id":"` + id4 + `","name":"ci","created_at":"2026-12-26T00:00:00Z","expire_at":"2027-01-31T00:00:00Z"}`)},
		"DELETE /account/" + id4 + "/token/" + id1: {204, ""},
	}
	args := []string{"token", "revoke", id1}

	t.Run("the right name revokes", func(t *testing.T) {
		calls := writable(t, routes)
		_, errOut, err := run(t, context.Background(), strings.NewReader("ci\n"), args...)
		require.NoError(t, err)
		require.Len(t, changes(*calls), 1)
		require.Equal(t, "DELETE", changes(*calls)[0].Method)
		require.Contains(t, errOut, "ci")
	})
	t.Run("another name sends nothing", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), strings.NewReader("c\n"), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		require.Empty(t, changes(*calls))
	})
	t.Run("--yes, and a script without it exits 2", func(t *testing.T) {
		calls := writable(t, routes)
		_, _, err := run(t, context.Background(), noTerminal(t), args...)
		require.Equal(t, 2, cli.ExitCode(err))
		_, _, err = run(t, context.Background(), noTerminal(t), append(args, "--yes")...)
		require.NoError(t, err)
		require.Len(t, changes(*calls), 1)
	})
}

func TestPermissionList_ShowsTheNames(t *testing.T) {
	writable(t, map[string]answer{"GET /permissions": {200, `{"data":["project/view","project/manage"]}`}})

	out, err := execute(t, "permission", "list", "-o", "json")

	require.NoError(t, err)
	require.Contains(t, out, "project/manage")
}
