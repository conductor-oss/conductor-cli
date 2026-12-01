package foundryurl_test

import (
	"net/url"
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

func TestRoutes(t *testing.T) {
	e := foundryurl.Endpoints{}
	for _, tc := range []struct {
		got  *url.URL
		want string
	}{
		{e.Root(), ""},
		{e.UnversionedAPI(), "/api"},
		{e.VersionedAPI(), "/api/v1"},
		{e.Deployments(), "/api/v1/deployments"},
		{e.Deployment("id/part"), "/api/v1/deployments/id%2Fpart"},
		{e.StartDeployment("id/part"), "/api/v1/deployments/id%2Fpart/start"},
		{e.StopDeployment("id/part"), "/api/v1/deployments/id%2Fpart/stop"},
		{e.ConfigureDeployment("id/part"), "/api/v1/deployments/id%2Fpart/configure"},
		{e.ScaleDeployment("id/part"), "/api/v1/deployments/id%2Fpart/scale"},
		{e.DeploymentLogs("id/part"), "/api/v1/deployments/id%2Fpart/logs"},
		{e.UpgradeDeployment("id/part"), "/api/v1/deployments/id%2Fpart/upgrade"},
		{e.Revisions("id/part"), "/api/v1/deployments/id%2Fpart/revisions"},
		{e.Revision("id/part", "revision/one"), "/api/v1/deployments/id%2Fpart/revisions/revision%2Fone"},
		{e.Runs(), "/api/v1/runs"},
		{e.Run("run/one"), "/api/v1/runs/run%2Fone"},
		{e.CancelRun("run/one"), "/api/v1/runs/run%2Fone/cancel"},
		{e.Artifacts(), "/api/v1/artifacts"},
		{e.Artifact("artifact/one"), "/api/v1/artifacts/artifact%2Fone"},
		{e.GenerateUploadURL(), "/api/v1/artifacts/generate-upload-url"},
		{e.PrepareArtifact(), "/api/v1/artifacts/prepare"},
		{e.Workspaces(), "/api/v1/workspaces"},
		{e.Workspace("workspace/one"), "/api/v1/workspaces/workspace%2Fone"},
		{e.WorkspaceProfiles(), "/api/v1/workspace-profiles"},
		{e.CurrentUser(), "/api/v1/users/me"},
		{e.CLILogin(), "/api/v1/users/cli"},
		{e.CLIToken("login/one"), "/api/v1/users/cli/login%2Fone/token"},
		{e.LoginApproval("a&b +"), "/users/login?cli=a%26b+%2B"},
		{e.APIKeys(), "/api/v1/users/api-keys"},
		{e.APIKey("app/one"), "/api/v1/users/api-keys/app%2Fone"},
		{e.RotateAPIKey("app/one"), "/api/v1/users/api-keys/app%2Fone/rotate"},
		{e.Secret("secret/name"), "/api/v1/secrets/secret%2Fname"},
		{foundryurl.Problem("not-found"), "https://foundry.example.com/problems/not-found"},
		{foundryurl.Example(), "https://foundry.example.com"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			if tc.got.String() != tc.want {
				t.Fatalf("URL = %q; want %q", tc.got, tc.want)
			}
		})
	}
}

func TestEndpointBases(t *testing.T) {
	for _, tc := range []struct{ base, want string }{
		{"https://foundry.example", "https://foundry.example/api/v1/deployments"},
		{"https://foundry.example/", "https://foundry.example/api/v1/deployments"},
		{" HTTPS://FOUNDRY.example/api/// ", "https://foundry.example/api/v1/deployments"},
		{"http://[::1]:8080/proxy/api/", "http://[::1]:8080/proxy/api/v1/deployments"},
		{"https://foundry.example/team%2Fone/api", "https://foundry.example/team%2Fone/api/v1/deployments"},
		{"https://foundry.example/myapi", "https://foundry.example/myapi/api/v1/deployments"},
		{"https://foundry.example/proxy%2Fapi", "https://foundry.example/proxy%2Fapi/api/v1/deployments"},
	} {
		t.Run(tc.base, func(t *testing.T) {
			e, err := foundryurl.New(tc.base)
			if err != nil {
				t.Fatal(err)
			}
			if got := e.Deployments().String(); got != tc.want {
				t.Fatalf("Deployments() = %q; want %q", got, tc.want)
			}
		})
	}
}

func TestBrowserAndAPIPaths(t *testing.T) {
	e, err := foundryurl.New("https://foundry.example/proxy/api")
	if err != nil {
		t.Fatal(err)
	}
	if got := e.CLIToken("id").String(); got != "https://foundry.example/proxy/api/v1/users/cli/id/token" {
		t.Fatalf("token URL = %q", got)
	}
	if got := e.LoginApproval("id").String(); got != "https://foundry.example/users/login?cli=id" {
		t.Fatalf("approval URL = %q", got)
	}
	e.Root().Host = "changed.example"
	e.VersionedAPI().Path = "/changed"
	if got := e.Root().String(); got != "https://foundry.example/proxy" {
		t.Fatalf("returned URL mutation changed endpoint: %q", got)
	}
}

func TestQueryParameters(t *testing.T) {
	e := foundryurl.Endpoints{}
	target := urlutil.WithQuery(e.Deployments(), url.Values{
		foundryurl.QueryAfter: {"cursor+next"}, foundryurl.QueryLimit: {"100"},
		foundryurl.QueryKind: {"WORKER"}, foundryurl.QueryName: {"app & worker"},
		foundryurl.QueryIgnoreCase: {"true"}, foundryurl.QueryWithResources: {"true"},
	})
	want := "/api/v1/deployments?after=cursor%2Bnext&ignoreCase=true&kind=WORKER&limit=100&name=app+%26+worker&withResources=true"
	if target.String() != want {
		t.Fatalf("deployment query = %q; want %q", target, want)
	}
	target = urlutil.WithQuery(e.Runs(), url.Values{foundryurl.QueryResourceID: {"id/part"}, foundryurl.QueryState: {"RUNNING"}})
	if got := target.String(); got != "/api/v1/runs?resourceId=id%2Fpart&state=RUNNING" {
		t.Fatalf("run query = %q", got)
	}
}

func TestInvalidBase(t *testing.T) {
	if _, err := foundryurl.New("https://foundry.example?token=secret"); err == nil {
		t.Fatal("accepted a base with a query")
	}
}
