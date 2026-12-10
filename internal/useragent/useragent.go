// Package useragent formats the CLI identity shared by API clients.
package useragent

import (
	"fmt"
	"strings"
)

// Format uses the HTTP product/version pattern with a labeled Git revision.
func Format(version, commit string) string {
	return fmt.Sprintf("conductor-cli/%s (git:%s)", version, strings.TrimSuffix(commit, " (modified)"))
}
