// internal/cli/output.go
package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"gopkg.in/yaml.v3"
)

// Mode selects how a response body is rendered.
type Mode int

const (
	// ModeAuto renders styled tables/key-value views on a TTY, and falls
	// back to raw JSON otherwise.
	ModeAuto Mode = iota
	// ModeJSON always renders raw indented JSON.
	ModeJSON
	// ModeTable always renders a table or key-value view, even when piped.
	ModeTable
	// ModeYAML always renders the body as YAML.
	ModeYAML
)

// ParseMode turns a --output flag value into a Mode, rejecting anything
// that isn't a mode the CLI actually implements. Without this, a typo
// silently fell through to the styled/auto renderer and the user got no
// diagnostic at all.
func ParseMode(value string) (Mode, error) {
	switch value {
	case "":
		return ModeAuto, nil
	case "table":
		return ModeTable, nil
	case "json":
		return ModeJSON, nil
	case "yaml":
		return ModeYAML, nil
	default:
		return ModeAuto, fmt.Errorf("%w: unknown --output value %q: must be %q, %q or %q, or omitted", ErrUsage, value, "table", "json", "yaml")
	}
}

// Render writes body (a raw JSON API response) to w, choosing table,
// key-value, or JSON rendering generically from the response's shape - never
// from which endpoint produced it. Control characters in table cells and keys
// are removed, so text from a customer's cloud cannot drive the terminal; JSON
// and YAML carry the body as it is.
func Render(w io.Writer, mode Mode, isTTY bool, body []byte) error {
	if mode == ModeYAML {
		var v any
		if err := yaml.Unmarshal(body, &v); err != nil {
			return fmt.Errorf("parse json: %w", err)
		}
		out, err := yaml.Marshal(v)
		if err != nil {
			return fmt.Errorf("encode yaml: %w", err)
		}
		_, err = w.Write(out)
		return err
	}

	if mode == ModeJSON || (mode == ModeAuto && !isTTY) {
		var buf bytes.Buffer
		if err := json.Indent(&buf, body, "", "  "); err != nil {
			return fmt.Errorf("indent json: %w", err)
		}
		buf.WriteByte('\n')
		_, err := w.Write(buf.Bytes())
		return err
	}

	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return fmt.Errorf("parse json: %w", err)
	}

	if obj, ok := v.(map[string]any); ok {
		if data, ok := obj["data"]; ok {
			if rows, ok := data.([]any); ok {
				return renderTable(w, rows)
			}
			if kv, ok := data.(map[string]any); ok {
				return renderKV(w, kv)
			}
		}
		return renderKV(w, obj)
	}
	if rows, ok := v.([]any); ok {
		return renderTable(w, rows)
	}
	_, err := fmt.Fprintln(w, clean(string(body)))
	return err
}

func renderTable(w io.Writer, rows []any) error {
	if len(rows) == 0 {
		_, err := fmt.Fprintln(w, "(no results)")
		return err
	}

	seen := map[string]bool{}
	var cols []string
	anyObjects := false
	for _, r := range rows {
		obj, ok := r.(map[string]any)
		if !ok {
			continue
		}
		anyObjects = true
		for k := range obj {
			if !seen[k] {
				seen[k] = true
				cols = append(cols, k)
			}
		}
	}
	if !anyObjects {
		for _, r := range rows {
			if _, err := fmt.Fprintln(w, clean(fmt.Sprint(r))); err != nil {
				return err
			}
		}
		return nil
	}
	sort.Strings(cols)

	headers := make([]string, len(cols))
	for i, c := range cols {
		headers[i] = clean(c)
	}
	headerStyle := lipgloss.NewStyle().Bold(true)
	t := table.New().
		Headers(headers...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			return lipgloss.NewStyle().PaddingLeft(1).PaddingRight(1)
		})

	for _, r := range rows {
		obj, _ := r.(map[string]any)
		row := make([]string, len(cols))
		for i, c := range cols {
			row[i] = clean(fmt.Sprint(obj[c]))
		}
		t.Row(row...)
	}
	_, err := fmt.Fprintln(w, t.Render())
	return err
}

func renderKV(w io.Writer, obj map[string]any) error {
	var keys []string
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	keyStyle := lipgloss.NewStyle().Bold(true)
	for _, k := range keys {
		if _, err := fmt.Fprintf(w, "%s: %s\n", keyStyle.Render(clean(k)), clean(fmt.Sprint(obj[k]))); err != nil {
			return err
		}
	}
	return nil
}

// clean removes control characters, which could carry terminal escape sequences.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
