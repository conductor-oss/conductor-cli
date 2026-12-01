package core

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
)

func TestWorkspaceSelection(t *testing.T) {
	for _, tc := range []struct {
		name, target, explicit, want, message string
		pages                                 []string
		status, exit                          int
	}{
		{name: "target name", target: "default", pages: []string{`{"items":[{"id":"workspace","name":"default"},{"id":"other","name":"other"}]}`}, want: "workspace"},
		{name: "target ID", target: "workspace", pages: []string{`{"items":[{"id":"workspace","name":"default"}]}`}, want: "workspace"},
		{name: "target on later page", target: "default", pages: []string{`{"items":[{"id":"other","name":"other"}],"nextCursor":"next"}`, `{"items":[{"id":"workspace","name":"default"}]}`}, want: "workspace"},
		{name: "unknown target", target: "missing", pages: []string{`{"items":[{"id":"workspace","name":"default"}]}`}, exit: 3, message: "workspace not found"},
		{name: "destination is not a target", target: "aws-k8s", pages: []string{`{"items":[{"id":"workspace","name":"default","destinationName":"aws-k8s"}]}`}, exit: 3, message: "workspace not found"},
		{name: "ambiguous name", target: "default", pages: []string{`{"items":[{"id":"a","name":"default"},{"id":"b","name":"default"}]}`}, exit: 4, message: "ambiguous workspace"},
		{name: "target matches explicit workspace", target: "default", explicit: "workspace", pages: []string{`{"items":[{"id":"workspace","name":"default"}]}`}, want: "workspace"},
		{name: "target conflicts with explicit workspace", target: "default", explicit: "other", pages: []string{`{"items":[{"id":"workspace","name":"default"}]}`}, exit: 2, message: "must match"},
		{name: "target missing ID", target: "default", pages: []string{`{"items":[{"name":"default"}]}`}, exit: 1, message: "omitted workspace ID"},
		{name: "target authorization error", target: "default", pages: []string{`{"message":"Access denied"}`}, status: 403, exit: 5, message: "Access denied"},
		{name: "explicit bypasses discovery", explicit: "selected", want: "selected"},
		{name: "sole workspace", pages: []string{`{"items":[{"id":"sole"}]}`}, want: "sole"},
		{name: "none", pages: []string{`{"items":[]}`}, exit: 2, message: "no accessible workspaces"},
		{name: "multiple", pages: []string{`{"items":[{"id":"a"},{"id":"b"}]}`}, exit: 2, message: "multiple accessible workspaces"},
		{name: "second workspace on later page", pages: []string{`{"items":[{"id":"a"}],"nextCursor":"next"}`, `{"items":[{"id":"b"}]}`}, exit: 2, message: "multiple accessible workspaces"},
		{name: "sole workspace on later page", pages: []string{`{"items":[],"nextCursor":"next"}`, `{"items":[{"id":"sole"}]}`}, want: "sole"},
		{name: "authorization error", pages: []string{`{"message":"Access denied"}`}, status: 403, exit: 5, message: "Access denied"},
		{name: "missing identity", pages: []string{`{"items":[{}]}`}, exit: 1, message: "omitted workspace ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &workspaceBackend{t: t, pages: tc.pages, status: tc.status}
			s := service(t, backend.serve)
			s.Connection.WorkspaceID = tc.explicit
			s.Connection.Target = tc.target
			got, err := s.resolveWorkspace(context.Background())
			if tc.exit == 0 {
				if err != nil || got != tc.want {
					t.Fatalf("workspace=%q error=%v", got, err)
				}
			} else if err == nil || fault.From(err).Exit != tc.exit || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("expected exit %d containing %q; got %v", tc.exit, tc.message, err)
			}
			if backend.calls != len(tc.pages) {
				t.Fatalf("discovery requests=%d, want %d", backend.calls, len(tc.pages))
			}
		})
	}
}

func TestCreateRejectsInvalidWorkspaceSelectionBeforeUpload(t *testing.T) {
	for _, tc := range []struct {
		name, target, explicit, message string
		exit                            int
	}{
		{name: "unknown target", target: "missing", message: "workspace not found", exit: 3},
		{name: "unknown target with workspace ID", target: "random", explicit: "junk", message: "workspace not found", exit: 3},
		{name: "conflicting selectors", target: "default", explicit: "other", message: "must match", exit: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := service(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || (r.URL.Path != foundryurl.Paths().Workspaces().EscapedPath() && r.URL.Path != foundryurl.Paths().Deployments().EscapedPath()) {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				if r.URL.Path == foundryurl.Paths().Workspaces().EscapedPath() {
					_, _ = io.WriteString(w, `{"items":[{"id":"workspace","name":"default"}]}`)
					return
				}
				_, _ = io.WriteString(w, `{"items":[]}`)
			})
			s.Connection.Target = tc.target
			s.Connection.WorkspaceID = tc.explicit
			_, err := s.Create(context.Background(), DeployRequest{TaskDefNames: []string{"conductor_foundry_integration"}, Name: "demo", Source: ArchiveSource{Path: "missing.zip"}})
			if err == nil || fault.From(err).Exit != tc.exit || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("workspace preflight: %v", err)
			}
		})
	}
}

type workspaceBackend struct {
	t             *testing.T
	pages         []string
	status, calls int
}

func (b *workspaceBackend) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.Path != foundryurl.Paths().Workspaces().EscapedPath() || r.URL.Query().Has(foundryurl.QueryLimit) {
		b.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
	}
	after := ""
	if b.calls > 0 {
		after = "next"
	}
	if r.URL.Query().Get(foundryurl.QueryAfter) != after {
		b.t.Errorf("incorrect cursor: %s", r.URL)
	}
	if b.calls >= len(b.pages) {
		b.t.Error("unexpected discovery request")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if b.status != 0 {
		w.WriteHeader(b.status)
	}
	_, _ = io.WriteString(w, b.pages[b.calls])
	b.calls++
}
