// Package wiremockurl defines WireMock administration URLs.
package wiremockurl

import (
	"net/url"

	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

const (
	adminSegment    = "__admin"
	healthSegment   = "health"
	mappingsSegment = "mappings"
	requestsSegment = "requests"
	removeSegment   = "remove"
	countSegment    = "count"
)

// Endpoints constructs administration URLs under a WireMock server root.
// Its zero value constructs absolute paths.
type Endpoints struct {
	root url.URL
}

// Paths constructs administration routes without a server origin or proxy prefix.
func Paths() Endpoints { return Endpoints{} }

func New(raw string) (Endpoints, error) {
	root, err := urlutil.ParseBase(raw)
	if err != nil {
		return Endpoints{}, err
	}
	return Endpoints{root: root}, nil
}

func (e Endpoints) Root() *url.URL { return urlutil.Join(e.root) }

func (e Endpoints) Admin() *url.URL { return urlutil.Join(e.root, adminSegment) }

func (e Endpoints) Health() *url.URL { return urlutil.Join(*e.Admin(), healthSegment) }

func (e Endpoints) Mappings() *url.URL { return urlutil.Join(*e.Admin(), mappingsSegment) }

func (e Endpoints) Mapping(id string) *url.URL { return urlutil.Join(*e.Mappings(), id) }

func (e Endpoints) Requests() *url.URL { return urlutil.Join(*e.Admin(), requestsSegment) }

func (e Endpoints) RemoveRequests() *url.URL {
	return urlutil.Join(*e.Requests(), removeSegment)
}

func (e Endpoints) CountRequests() *url.URL {
	return urlutil.Join(*e.Requests(), countSegment)
}
