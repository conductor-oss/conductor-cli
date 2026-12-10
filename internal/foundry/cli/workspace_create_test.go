package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

const workspaceProfileID = "0199a013-0001-7000-8000-000000000031"

func workspaceCreateArgs() []string {
	return []string{"workspace", "create", "--name", "demo", "--profile-id", workspaceProfileID, "--profile-version", "2", "--destination-name", "local-k8s"}
}

func TestWorkspaceCreateRequest(t *testing.T) {
	for _, description := range []string{"", "A workspace\nfor testing"} {
		t.Run(description, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodPost || r.URL.RequestURI() != foundryurl.Paths().Workspaces().EscapedPath() {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				checkWorkspaceCreateBody(t, r, description)
				var response map[string]any
				if err := json.Unmarshal(testutil.Fixture(t, "workspace-created"), &response); err != nil {
					t.Error(err)
				}
				response["description"] = description
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			args := append(workspaceCreateArgs(), "--json", "--target", "unrelated", "--workspace-id", "other")
			if description != "" {
				args = append(args, "--description", description)
			}
			code, out, stderr := invoke(t, server.URL, args, "")
			if code != 0 || stderr != "" || calls.Load() != 1 {
				t.Fatalf("exit=%d calls=%d stdout=%s stderr=%s", code, calls.Load(), out, stderr)
			}
			var workspace foundry.Workspace
			if err := json.Unmarshal([]byte(out), &workspace); err != nil {
				t.Fatal(err)
			}
			checkCreatedWorkspace(t, workspace, description)
		})
	}
}

func checkWorkspaceCreateBody(t *testing.T, r *http.Request, description string) {
	t.Helper()
	want := map[string]any{
		"name": "demo", "profile": map[string]any{"id": workspaceProfileID, "version": float64(2)},
		"destinationName": "local-k8s",
	}
	if description != "" {
		want["description"] = description
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Error(err)
	}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("request=%v; want=%v", body, want)
	}
}

func checkCreatedWorkspace(t *testing.T, workspace foundry.Workspace, description string) {
	t.Helper()
	want := foundry.Workspace{
		ID: "0199a013-0001-7000-8000-000000000030", Name: "demo", State: "READY", DestinationName: "local-k8s",
		Profile: &foundry.WorkspaceProfileReference{ID: workspaceProfileID, Version: 2}, Description: description,
	}
	if !reflect.DeepEqual(workspace, want) {
		t.Fatalf("workspace=%+v; want=%+v", workspace, want)
	}
}

func TestWorkspaceCreateValidation(t *testing.T) {
	for _, tc := range []struct{ name, flag, value string }{
		{"empty name", "--name", ""},
		{"blank name", "--name", " \t"},
		{"name exceeds ASCII limit", "--name", strings.Repeat("a", 201)},
		{"name exceeds UTF-16 limit", "--name", strings.Repeat("\U00010400", 101)},
		{"empty profile ID", "--profile-id", ""},
		{"invalid profile ID", "--profile-id", "not-a-uuid"},
		{"zero profile version", "--profile-version", "0"},
		{"negative profile version", "--profile-version", "-1"},
		{"profile version overflows int32", "--profile-version", "2147483648"},
		{"nonnumeric profile version", "--profile-version", "latest"},
		{"empty destination name", "--destination-name", ""},
		{"blank destination name", "--destination-name", " "},
		{"destination name exceeds limit", "--destination-name", strings.Repeat("a", 201)},
		{"description exceeds ASCII limit", "--description", strings.Repeat("a", 2001)},
		{"description exceeds UTF-16 limit", "--description", strings.Repeat("\U00010400", 1001)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append(workspaceCreateArgs(), tc.flag, tc.value)
			code, out, stderr := invoke(t, "", args, "")
			if code != 2 || out != "" || !strings.Contains(stderr, tc.flag) {
				t.Fatalf("exit=%d stdout=%s stderr=%s", code, out, stderr)
			}
		})
	}
}

func TestWorkspaceCreateRequiredFlags(t *testing.T) {
	for _, flag := range []string{"--name", "--profile-id", "--profile-version", "--destination-name"} {
		t.Run("missing "+flag, func(t *testing.T) {
			args := workspaceCreateArgs()
			for i, arg := range args {
				if arg == flag {
					args = append(args[:i], args[i+2:]...)
					break
				}
			}
			code, out, stderr := invoke(t, "", args, "")
			if code != 2 || out != "" || !strings.Contains(stderr, "required flag") {
				t.Fatalf("exit=%d stdout=%s stderr=%s", code, out, stderr)
			}
		})
	}
}

func TestWorkspaceCreateLengthBoundaries(t *testing.T) {
	request := foundry.CreateWorkspaceRequest{
		Name: strings.Repeat("\U00010400", 100), DestinationName: strings.Repeat("a", 200),
		Profile:     foundry.WorkspaceProfileReference{ID: workspaceProfileID, Version: 2147483647},
		Description: strings.Repeat("\U00010400", 1000),
	}
	if err := validateWorkspaceCreate(request); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceCreateOutputAndDiscovery(t *testing.T) {
	server := testutil.NewServer(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--format", "{{.profile.id}}:{{.profile.version}}"}, workspaceProfileID + ":2\n"},
		{[]string{"--csv", "--no-headers"}, "demo,0199a013-0001-7000-8000-000000000030,READY,local-k8s\r\n"},
	} {
		code, out, stderr := invoke(t, server.URL, append(workspaceCreateArgs(), tc.args...), "")
		if code != 0 || out != tc.want || stderr != "" {
			t.Fatalf("exit=%d stdout=%s stderr=%s", code, out, stderr)
		}
	}
	code, out, stderr := invoke(t, "", []string{"workspace", "create", "--help"}, "")
	if code != 0 || !strings.Contains(out, "--profile-version") || strings.Contains(out, "--wait") {
		t.Fatalf("help: exit=%d stdout=%s stderr=%s", code, out, stderr)
	}
}
