// Package lokiurl defines Loki API URLs.
package lokiurl

import (
	"net/url"

	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

const (
	lokiSegment       = "loki"
	apiSegment        = "api"
	apiVersion        = "v1"
	queryRangeSegment = "query_range"

	QueryExpression = "query"
	QuerySince      = "since"
	QueryLimit      = "limit"
)

// Endpoints constructs routes under a Loki root, including any proxy prefix.
type Endpoints struct {
	root url.URL
}

func New(raw string) (Endpoints, error) {
	root, err := urlutil.ParseBase(raw)
	return Endpoints{root: root}, err
}

func (e Endpoints) QueryRange() *url.URL {
	return urlutil.Join(e.root, lokiSegment, apiSegment, apiVersion, queryRangeSegment)
}
