package foundry

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestLifecycleRequestContracts(t *testing.T) {
	cases := []struct {
		method, path, body string
		call               func(*Client, context.Context) (Accepted, error)
	}{
		{"DELETE", foundryurl.Paths().Deployment("id/part").EscapedPath(), "", func(c *Client, ctx context.Context) (Accepted, error) { return c.RetireDeployment(ctx, "id/part") }},
		{"POST", foundryurl.Paths().StartDeployment("id/part").EscapedPath(), "", func(c *Client, ctx context.Context) (Accepted, error) { return c.StartDeployment(ctx, "id/part") }},
		{"POST", foundryurl.Paths().StopDeployment("id/part").EscapedPath(), "", func(c *Client, ctx context.Context) (Accepted, error) { return c.StopDeployment(ctx, "id/part") }},
		{"POST", foundryurl.Paths().ScaleDeployment("id/part").EscapedPath(), `{"replicas":2}`, func(c *Client, ctx context.Context) (Accepted, error) { return c.ScaleDeployment(ctx, "id/part", 2) }},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path {
					t.Errorf("request: %s %s", r.Method, r.URL)
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != tc.body {
					t.Errorf("body=%s; want=%s: %v", body, tc.body, err)
				}
				if r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("Content-Type=%s", r.Header.Get("Content-Type"))
				}
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(Accepted{RunID: "run", State: "ACCEPTED", StatusURL: foundryurl.Paths().Run("run").EscapedPath(), Subject: ResourceReference{Kind: "DEPLOYMENT", ID: "id/part", URL: foundryurl.Paths().Deployment("id/part").EscapedPath()}})
			}))
			defer server.Close()
			c, err := New(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseIdleConnections()
			accepted, err := tc.call(c, context.Background())
			want := Accepted{RunID: "run", State: "ACCEPTED", StatusURL: foundryurl.Paths().Run("run").EscapedPath(), Subject: ResourceReference{Kind: "DEPLOYMENT", ID: "id/part", URL: foundryurl.Paths().Deployment("id/part").EscapedPath()}}
			if err != nil || accepted != want {
				t.Fatalf("accepted=%+v error=%v", accepted, err)
			}
		})
	}
}

func TestUnsupportedOperationsDoNotInventRoutes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unsupported operation made an HTTP request") }))
	defer server.Close()
	c, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	ctx := context.Background()
	_, e1 := c.GetTags(ctx, "id")
	_, e2 := c.AddTags(ctx, "id", nil)
	_, e3 := c.DeleteTags(ctx, "id", nil)
	_, e5 := c.RollbackDeployment(ctx, "id", 1)
	_, e6 := c.ListSnapshots(ctx, "id")
	_, e7 := c.TakeSnapshot(ctx, "id", "")
	_, e8 := c.ResumeSnapshot(ctx, "id", "")
	for _, err := range []error{e1, e2, e3, e5, e6, e7, e8, c.RequireRevisionCreation(ctx, "id"), c.RequireTagReads(ctx), c.RequireTagWrites(ctx)} {
		if err == nil || fault.From(err).Exit != 6 {
			t.Fatalf("unsupported: %v", err)
		}
	}
}

func TestRunRequestContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != foundryurl.Paths().Run("run/id").EscapedPath() {
			t.Errorf("request: %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"runId":"run/id","action":"SCALE","state":"RUNNING","stages":[{"stageId":"stage","action":"SCALE","state":"RUNNING"}],"progress":{"phase":"SCALE","message":"Waiting for readiness"}}`)
	}))
	defer server.Close()
	c, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	run, err := c.GetRun(context.Background(), "run/id")
	if err != nil || run.RunID != "run/id" || run.Action != "SCALE" || run.State != "RUNNING" {
		t.Fatalf("run=%+v error=%v", run, err)
	}
	if len(run.Stages) != 1 || run.Stages[0] != (Stage{StageID: "stage", Action: "SCALE", State: "RUNNING"}) {
		t.Fatalf("stages=%+v", run.Stages)
	}
	if run.Progress == nil || *run.Progress != (RunProgress{Phase: "SCALE", Message: "Waiting for readiness"}) {
		t.Fatalf("progress=%+v", run.Progress)
	}
}

func TestRevisionLabelResolvesUUIDAcrossPages(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.RequestURI())
		switch len(calls) {
		case 1:
			_, _ = io.WriteString(w, `{"items":[],"nextCursor":"next"}`)
		case 2:
			_, _ = io.WriteString(w, `{"items":[{"id":"revision-id","revision":"v2","artifactId":"artifact-id","imageReference":"image@sha256:abc"}]}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	c, err := New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	r, err := c.GetRevision(context.Background(), "deployment-id", 2)
	if err != nil || r.ID != "revision-id" || r.ArtifactID != "artifact-id" || r.ImageReference != "image@sha256:abc" {
		t.Fatalf("revision=%+v: %v", r, err)
	}
	want := []string{foundryurl.Paths().Revisions("deployment-id").EscapedPath(), urlutil.WithQuery(foundryurl.Paths().Revisions("deployment-id"), url.Values{foundryurl.QueryAfter: {"next"}}).RequestURI()}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls=%v", calls)
	}
}
func TestV1RequestBodies(t *testing.T) {
	cases := []struct {
		path, want, response string
		call                 func(*Client) error
	}{
		{foundryurl.Paths().GenerateUploadURL().EscapedPath(), `{"workspaceId":"workspace"}`, `{}`, func(c *Client) error { _, e := c.GenerateUploadURL(context.Background(), "workspace"); return e }},
		{foundryurl.Paths().PrepareArtifact().EscapedPath(), `{"name":"artifact name","uploadId":"opaque"}`, `{}`, func(c *Client) error {
			_, e := c.PrepareArtifact(context.Background(), "artifact name", "opaque")
			return e
		}},
		{foundryurl.Paths().Deployments().EscapedPath(), `{"name":"demo","kind":"WORKER","artifactId":"artifact","workspaceId":"workspace","configuration":{"workerAuthentication":"MANAGED","taskDefNames":["invoice","receipt"],"capacity":{"mode":"PROVISIONED","minInstances":1,"maxInstances":1}}}`, `{}`, func(c *Client) error {
			_, e := c.CreateDeployment(context.Background(), CreateDeploymentRequest{Name: "demo", Kind: "WORKER", ArtifactID: "artifact", WorkspaceID: "workspace", Configuration: DeploymentConfiguration{WorkerAuthentication: "MANAGED", TaskDefNames: []string{"invoice", "receipt"}, Capacity: &CapacityPolicy{Mode: "PROVISIONED", MinInstances: 1, MaxInstances: 1}}})
			return e
		}},
		{foundryurl.Paths().UpgradeDeployment("deployment-id").EscapedPath(), `{"artifactId":"artifact"}`, `{}`, func(c *Client) error {
			_, e := c.UpgradeDeployment(context.Background(), "deployment-id", "artifact")
			return e
		}},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Errorf("request: %s %s", r.Method, r.URL)
				}
				var got, want any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body=%v; want=%v", got, want)
				}
				_, _ = io.WriteString(w, tc.response)
			}))
			defer server.Close()
			c, err := New(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseIdleConnections()
			if err = tc.call(c); err != nil {
				t.Fatal(err)
			}
		})
	}
}
