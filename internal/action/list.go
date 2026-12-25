package action

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

// ErrNotFound is returned by Find when the list holds no item with the id.
var ErrNotFound = errors.New("not found")

// Fetch asks the API for one page of a list and returns its status and raw body.
type Fetch func(ctx context.Context, page *client.Pagination) (body []byte, status int, err error)

type listBody struct {
	Data []json.RawMessage `json:"data"`
	Meta struct {
		Total int `json:"total"`
	} `json:"meta"`
}

// ListAll fetches pages until one is short and returns the items as one body: {"data": [...], "meta": {"total": n}}.
func ListAll(ctx context.Context, fetch Fetch) ([]byte, error) {
	perPage := 1000
	all := listBody{Data: []json.RawMessage{}}
	for page := 1; ; page++ {
		body, status, err := fetch(ctx, &client.Pagination{Page: &page, PerPage: &perPage})
		if err != nil {
			return nil, fmt.Errorf("fetch page %d: %w", page, err)
		}
		if err := cli.CheckStatus(status, body); err != nil {
			return nil, err
		}

		var got listBody
		if err := json.Unmarshal(body, &got); err != nil {
			return nil, fmt.Errorf("parse page %d: %w", page, err)
		}
		all.Data = append(all.Data, got.Data...)
		if len(got.Data) < perPage {
			break
		}
	}

	all.Meta.Total = len(all.Data)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(all); err != nil {
		return nil, fmt.Errorf("encode list: %w", err)
	}
	return out.Bytes(), nil
}

// Find returns the item of a list body that has the id, for lists the API cannot read item by item.
func Find(list []byte, id string) ([]byte, error) {
	var body listBody
	if err := json.Unmarshal(list, &body); err != nil {
		return nil, fmt.Errorf("parse list: %w", err)
	}
	for _, item := range body.Data {
		var found struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(item, &found); err != nil {
			return nil, fmt.Errorf("parse item: %w", err)
		}
		if strings.EqualFold(found.ID, id) {
			return item, nil
		}
	}
	return nil, fmt.Errorf("%w: no item with id %s", ErrNotFound, id)
}
