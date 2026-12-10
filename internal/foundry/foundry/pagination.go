package foundry

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"strconv"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

func pages[T any](ctx context.Context, c *Client, path *url.URL, filters url.Values) ([]T, error) {
	result := []T{}
	seen := map[string]bool{}
	cursor := ""
	for {
		query := url.Values{}
		if c.PageSize > 0 {
			query.Set(foundryurl.QueryLimit, strconv.Itoa(c.PageSize))
		}
		maps.Copy(query, filters)
		if cursor != "" {
			query.Set(foundryurl.QueryAfter, cursor)
		}
		var page Page[T]
		if err := c.do(ctx, http.MethodGet, path, query, nil, &page); err != nil {
			return nil, err
		}
		result = append(result, page.Items...)
		cursor = page.NextCursor
		if cursor == "" {
			return result, nil
		}
		if seen[cursor] {
			return nil, fault.New(1, "repeated pagination cursor")
		}
		seen[cursor] = true
	}
}
