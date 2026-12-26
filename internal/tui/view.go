// Package tui is the full-screen app: one table at a time, over the same API
// the commands use. A screen is a View; the model draws and refreshes it.
package tui

import (
	"context"
	"strings"
)

// Row is one API object as returned, so fields newer than the CLI still show in details and YAML.
type Row map[string]any

// lookup is the field of a row at a dotted path, such as account.name.
func lookup(r Row, key string) any {
	var v any = map[string]any(r)
	for _, k := range strings.Split(key, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// Column is one table column.
type Column struct {
	Title string
	// Key is the field of the row, and the order_field the API sorts by.
	Key string
	// Status marks a status: coloured, with the word always printed.
	Status bool
	// NoSort is set where the API does not sort by Key.
	NoSort bool
}

// Query is what one request for a page asks.
type Query struct {
	// Project is the slug of the project the screen is in; empty when none is open.
	Project    string
	Page       int
	PerPage    int
	OrderField string
	Desc       bool
	// Filters are the API's own filters, from `/key=value`.
	Filters map[string]string
}

// Page is one answer: the rows and how many exist in all.
type Page struct {
	Rows  []Row
	Total int
}

// Target is what Enter opens on a row: a screen and the filters it keeps while it is open.
type Target struct {
	Screen string
	// Project is set when opening the screen changes the project.
	Project string
	Scope   map[string]string
}

// View is a screen: a kind of resource, its columns and how to load a page of it.
type View struct {
	// Name is what `:name` goes to.
	Name    string
	Title   string
	Columns []Column
	// Action is the id of the action in action.All that the screen shows.
	Action string
	// ID is the field of a row that identifies it; "id" when empty.
	ID string
	// Filters are the keys `/key=value` accepts.
	Filters []string
	Fetch   func(ctx context.Context, q Query) (Page, error)
	// Open is what Enter opens on a row; nil when the row has no children and Enter shows its details.
	Open func(r Row) Target
	// Explain gives lines for the details of a row: a new line, or the text of a field of the row.
	Explain func(r Row) map[string]string
}
