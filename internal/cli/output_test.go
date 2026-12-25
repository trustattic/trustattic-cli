package cli_test

import (
	"bytes"
	"testing"
	"unicode"

	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

func TestRender_JSONMode_PrintsIndentedJSON(t *testing.T) {
	var buf bytes.Buffer
	err := cli.Render(&buf, cli.ModeJSON, true, []byte(`{"id":"1","name":"acme"}`))
	require.NoError(t, err)
	require.Contains(t, buf.String(), "\"name\": \"acme\"")
}

func TestRender_NonTTY_PrintsJSONEvenInAutoMode(t *testing.T) {
	var buf bytes.Buffer
	err := cli.Render(&buf, cli.ModeAuto, false, []byte(`{"id":"1"}`))
	require.NoError(t, err)
	require.Contains(t, buf.String(), "\"id\": \"1\"")
}

func TestRender_TTY_ArrayUnderData_RendersAsTable(t *testing.T) {
	var buf bytes.Buffer
	body := []byte(`{"data":[{"id":"1","name":"acme"},{"id":"2","name":"globex"}]}`)
	err := cli.Render(&buf, cli.ModeAuto, true, body)
	require.NoError(t, err)
	out := buf.String()
	require.Contains(t, out, "acme")
	require.Contains(t, out, "globex")
	require.Contains(t, out, "id")
	require.Contains(t, out, "name")
}

func TestRender_TTY_EmptyDataArray_PrintsNoResults(t *testing.T) {
	var buf bytes.Buffer
	err := cli.Render(&buf, cli.ModeAuto, true, []byte(`{"data":[]}`))
	require.NoError(t, err)
	require.Contains(t, buf.String(), "no results")
}

func TestRender_TTY_PlainObject_RendersAsKeyValue(t *testing.T) {
	var buf bytes.Buffer
	err := cli.Render(&buf, cli.ModeAuto, true, []byte(`{"id":"1","name":"acme"}`))
	require.NoError(t, err)
	out := buf.String()
	require.Contains(t, out, "id")
	require.Contains(t, out, "1")
	require.Contains(t, out, "name")
	require.Contains(t, out, "acme")
}

func TestRender_TTY_ObjectUnderData_RendersAsKeyValue(t *testing.T) {
	var buf bytes.Buffer
	err := cli.Render(&buf, cli.ModeAuto, true, []byte(`{"data":{"create":true,"delete":false}}`))
	require.NoError(t, err)
	out := buf.String()
	require.Contains(t, out, "create")
	require.Contains(t, out, "true")
	require.Contains(t, out, "delete")
	require.Contains(t, out, "false")
	require.NotContains(t, out, "map[")
}

func TestRender_TTY_ArrayOfScalarsUnderData_PrintsEachValue(t *testing.T) {
	var buf bytes.Buffer
	err := cli.Render(&buf, cli.ModeAuto, true, []byte(`{"data":["a","b","c"]}`))
	require.NoError(t, err)
	out := buf.String()
	require.Contains(t, out, "a")
	require.Contains(t, out, "b")
	require.Contains(t, out, "c")
}

func TestParseMode_AcceptsEmptyTableJSONAndYAML(t *testing.T) {
	for value, want := range map[string]cli.Mode{"": cli.ModeAuto, "table": cli.ModeTable, "json": cli.ModeJSON, "yaml": cli.ModeYAML} {
		mode, err := cli.ParseMode(value)
		require.NoError(t, err, value)
		require.Equal(t, want, mode, value)
	}
}

func TestParseMode_RejectsAnythingElse(t *testing.T) {
	_, err := cli.ParseMode("xml")
	require.Error(t, err)
	require.Contains(t, err.Error(), `unknown --output value "xml"`)
	require.Contains(t, err.Error(), `"json"`)
	require.ErrorIs(t, err, cli.ErrUsage)
}

func TestRender_TableMode_IsATableEvenWhenPiped(t *testing.T) {
	var buf bytes.Buffer
	err := cli.Render(&buf, cli.ModeTable, false, []byte(`{"data":[{"id":"1","name":"acme"}]}`))
	require.NoError(t, err)
	out := buf.String()
	require.Contains(t, out, "name")
	require.Contains(t, out, "acme")
	require.NotContains(t, out, `"name"`, "a table, not JSON")
}

func TestRender_YAMLMode_PrintsTheBodyAsYAML(t *testing.T) {
	var buf bytes.Buffer
	err := cli.Render(&buf, cli.ModeYAML, true, []byte(`{"data":[{"id":"1","count":1000000,"ok":true}],"meta":{"total":1}}`))
	require.NoError(t, err)
	require.Equal(t, "data:\n    - count: 1000000\n      id: \"1\"\n      ok: true\nmeta:\n    total: 1\n", buf.String())
}

func TestRender_Table_RemovesControlCharacters(t *testing.T) {
	var buf bytes.Buffer
	body := []byte(`{"data":[{"id":"1","name":"a\u001b[31mred\u0007\nline\ttab\u009b"}]}`)
	require.NoError(t, cli.Render(&buf, cli.ModeTable, true, body))
	out := buf.String()
	require.Contains(t, out, "a[31mredlinetab")
	for _, r := range out {
		if r != '\n' {
			require.False(t, unicode.IsControl(r), "control character %U in the table", r)
		}
	}
}

func TestRender_KeyValue_RemovesControlCharactersFromKeysAndValues(t *testing.T) {
	var buf bytes.Buffer
	body := []byte(`{"na\u001bme":"a\u0007b"}`)
	require.NoError(t, cli.Render(&buf, cli.ModeTable, true, body))
	out := buf.String()
	require.Contains(t, out, "name")
	require.Contains(t, out, "ab")
	require.NotContains(t, out, "\x1b")
	require.NotContains(t, out, "\x07")
}

func TestRender_JSON_KeepsTheBodyUnchanged(t *testing.T) {
	var buf bytes.Buffer
	body := []byte(`{"name":"a\u001b[31mred"}`)
	require.NoError(t, cli.Render(&buf, cli.ModeJSON, true, body))
	require.Contains(t, buf.String(), `a\u001b[31mred`)
}
