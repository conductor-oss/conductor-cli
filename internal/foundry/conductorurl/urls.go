// Package conductorurl defines Conductor API URLs.
package conductorurl

import (
	"net/url"

	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

const (
	tokenSegment = "token"
	usersSegment = "users"
)

// Endpoints constructs routes under a Conductor API base, including its API prefix.
type Endpoints struct {
	base url.URL
}

func New(raw string) (Endpoints, error) {
	base, err := urlutil.ParseBase(raw)
	return Endpoints{base: base}, err
}

func (e Endpoints) Token() *url.URL { return urlutil.Join(e.base, tokenSegment) }

func (e Endpoints) User(name string) *url.URL { return urlutil.Join(e.base, usersSegment, name) }
