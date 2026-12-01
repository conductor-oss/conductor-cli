// Package testutil serves the repository's WireMock fixtures to unit tests.
package testutil

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

const DeploymentID = "0199a013-0001-7000-8000-000000000001"
const RunID = "0199a013-0001-7000-8000-000000000002"

func Root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "../../../test/foundry")
}
func Fixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(Root(), "fixtures/foundry/__files", name+".json")) //nolint:gosec // Test-owned fixture names.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type mapping struct {
	Request struct {
		Method, URLPath, URLPathPattern string
		QueryParameters                 map[string]struct{ EqualTo string }
	}
	Response struct {
		Status       int
		Headers      map[string]string
		BodyFileName string
		JSONBody     json.RawMessage
		Body         string
	}
	ScenarioName, RequiredScenarioState, NewScenarioState string
}
type Server struct {
	*httptest.Server
	mu       sync.Mutex
	Requests []string
	states   map[string]string
	mappings []mapping
	t        testing.TB
}

func NewServer(t testing.TB) *Server {
	t.Helper()
	s := &Server{states: map[string]string{}, t: t}
	files, err := filepath.Glob(filepath.Join(Root(), "fixtures/foundry/mappings/*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // Files in the test fixture directory.
		if err != nil {
			t.Fatal(err)
		}
		var m mapping
		if err = json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		s.mappings = append(s.mappings, m)
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}
func (s *Server) Log() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.Requests...)
}
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Requests = append(s.Requests, r.Method+" "+r.URL.RequestURI())
	for _, m := range s.mappings {
		if !s.matches(m, r) {
			continue
		}
		for k, v := range m.Response.Headers {
			w.Header().Set(k, v)
		}
		if m.NewScenarioState != "" {
			s.states[m.ScenarioName] = m.NewScenarioState
		}
		w.WriteHeader(m.Response.Status)
		_, _ = w.Write(s.body(m, r)) //nolint:gosec // Test server returns fixed API fixtures.
		return
	}
	http.Error(w, `{"code":"NOT_FOUND","detail":"No endpoint matches"}`, http.StatusNotFound)
}
func (s *Server) matches(m mapping, r *http.Request) bool {
	for key, match := range m.Request.QueryParameters {
		if r.URL.Query().Get(key) != match.EqualTo {
			return false
		}
	}
	if m.Request.Method != r.Method {
		return false
	}
	if m.Request.URLPath != "" && m.Request.URLPath != r.URL.Path {
		return false
	}
	if m.Request.URLPathPattern != "" {
		if !regexp.MustCompile("^(?:" + m.Request.URLPathPattern + ")$").MatchString(r.URL.Path) {
			return false
		}
	}
	if m.ScenarioName != "" {
		state := s.states[m.ScenarioName]
		if state == "" {
			state = "Started"
		}
		if state != m.RequiredScenarioState {
			return false
		}
	}
	return true
}
func (s *Server) body(m mapping, r *http.Request) []byte {
	if m.Response.BodyFileName != "" {
		data := Fixture(s.t, strings.TrimSuffix(m.Response.BodyFileName, ".json"))
		return []byte(strings.ReplaceAll(string(data), "{{request.baseUrl}}", urlutil.Origin(urlutil.HTTP, r.Host).String()))
	}
	if m.Response.JSONBody != nil {
		return m.Response.JSONBody
	}
	return []byte(m.Response.Body)
}

// Config writes a configuration file for FOUNDRY_CONFIG, isolating tests from the user's own.
func Config(t testing.TB, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
