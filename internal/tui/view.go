// Package tui is the full-screen app: one table at a time, over the same API
// the commands use. A screen is a View; the model draws and refreshes it.
package tui

import "context"

// Row is one API object as returned, so fields newer than the CLI still show in details and YAML.
type Row map[string]any

// Column is one table column.
type Column struct {
	Title string
	// Key is the field of the row, and the order_field the API sorts by.
	Key string
	// Status marks a status: coloured, with the word always printed.
	Status bool
}

// Query is what one request for a page asks.
type Query struct {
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

// View is a screen: a kind of resource, its columns and how to load a page of it.
type View struct {
	// Name is what `:name` goes to.
	Name    string
	Title   string
	Columns []Column
	// Filters are the keys `/key=value` accepts.
	Filters []string
	Fetch   func(ctx context.Context, q Query) (Page, error)
}
