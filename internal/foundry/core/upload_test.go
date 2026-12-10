package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundryurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testurl"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
	"github.com/conductor-oss/conductor-cli/internal/foundry/urlutil"
)

type preparationBackend struct {
	t               *testing.T
	data            []byte
	tickets, puts   int
	workspaces      int
	prepared, built bool
}

func (b *preparationBackend) serve(w http.ResponseWriter, r *http.Request) {
	switch r.Method + " " + r.URL.Path {
	case "GET " + foundryurl.Paths().Workspaces().EscapedPath():
		b.workspaces++
		_, _ = io.WriteString(w, `{"items":[{"id":"workspace","name":"default"}]}`)
	case "GET " + foundryurl.Paths().Deployments().EscapedPath():
		respond(b.t, w, "deployments-empty")
	case "POST " + foundryurl.Paths().GenerateUploadURL().EscapedPath():
		b.ticket(w, r)
	case "PUT /storage":
		b.upload(w, r)
	case "POST " + foundryurl.Paths().PrepareArtifact().EscapedPath():
		b.prepare(w, r)
	case "GET " + foundryurl.Paths().Run("0199a013-0001-7000-8000-000000000006").EscapedPath():
		if !b.prepared {
			b.t.Error("polled before preparation")
		}
		respond(b.t, w, "prepare-job")
	case "GET " + foundryurl.Paths().Artifact("0199a013-0001-7000-8000-000000000004").EscapedPath():
		b.built = true
		respond(b.t, w, "artifact")
	case "POST " + foundryurl.Paths().Deployments().EscapedPath():
		b.deploy(w, r)
	case "GET " + foundryurl.Paths().Run(testutil.RunID).EscapedPath():
		respond(b.t, w, "run")
	default:
		b.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusInternalServerError)
	}
}
func (b *preparationBackend) ticket(w http.ResponseWriter, r *http.Request) {
	b.tickets++
	var body map[string]string
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["workspaceId"] != "workspace" {
		b.t.Errorf("workspace body: %v %v", body, err)
	}
	_ = json.NewEncoder(w).Encode(foundry.UploadTicket{SignedURL: foundry.SignedURL{UploadURL: urlutil.WithQuery(testurl.New(*urlutil.Origin(urlutil.HTTP, r.Host)).Storage(), url.Values{testurl.QuerySecret: {"hidden"}}).String(), UploadHeaders: map[string]string{"Content-Type": "application/zip"}, ExpiresAt: time.Now().Add(time.Hour)}, UploadID: strings.Repeat("x", b.tickets), Method: "PUT"})
}
func (b *preparationBackend) upload(w http.ResponseWriter, r *http.Request) {
	b.puts++
	if r.Header.Get("Authorization") != "" || r.Header.Get("Content-Type") != "application/zip" {
		b.t.Error("storage headers")
	}
	body, err := io.ReadAll(r.Body)
	if err != nil || !bytes.Equal(body, b.data) {
		b.t.Error("upload changed bytes")
	}
	if b.puts == 1 {
		w.WriteHeader(http.StatusForbidden)
	}
}
func (b *preparationBackend) prepare(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["uploadId"] != "xx" || !strings.HasPrefix(body["name"], "new demo-") || len(body["name"]) != len("new demo-")+12 {
		b.t.Errorf("prepare did not use refreshed upload identity: %v %v", body, err)
	}
	b.prepared = true
	respond(b.t, w, "prepare-accepted")
}
func (b *preparationBackend) deploy(w http.ResponseWriter, r *http.Request) {
	if !b.built {
		b.t.Error("deployed before artifact was ready")
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		b.t.Error(err)
	}
	if body["artifactId"] != "0199a013-0001-7000-8000-000000000004" || body["runtimeMode"] != nil || body["name"] != "new demo" {
		b.t.Errorf("deployment: %v", body)
	}
	respond(b.t, w, "accepted")
}
func TestPrepareAndDeployAfterUploadRefresh(t *testing.T) {
	b := &preparationBackend{t: t, data: makeZIP(t, "build-spec.yaml", "app.jar")}
	s := service(t, b.serve)
	s.Connection.Target = "default"
	result, err := s.Create(context.Background(), DeployRequest{TaskDefNames: []string{"conductor_foundry_integration"}, Name: "new demo", Source: ArchiveSource{Reader: bytes.NewReader(b.data), FileName: "app.zip"}, Wait: WaitPolicy{Enabled: true}})
	if err != nil || result.ID != testutil.DeploymentID || result.State != "SUCCEEDED" || result.Image.ArtifactID == "" || b.tickets != 2 || b.puts != 2 {
		t.Fatalf("create: %+v %v; tickets=%d puts=%d", result, err, b.tickets, b.puts)
	}
}
func TestUploadRequiresWorkspaceBeforeReadingArchive(t *testing.T) {
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != foundryurl.Paths().Workspaces().EscapedPath() {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"items":[]}`)
	})
	s.Connection.WorkspaceID = ""
	_, err := s.Upload(context.Background(), ArchiveSource{Path: "missing"})
	if err == nil || fault.From(err).Exit != 2 || !strings.Contains(err.Error(), "no accessible workspaces") {
		t.Fatalf("workspace: %v", err)
	}
}

func TestCreateInfersWorkspaceOnceAndKeepsItForUploadRefresh(t *testing.T) {
	b := &preparationBackend{t: t, data: makeZIP(t, "build-spec.yaml", "app.jar")}
	s := service(t, b.serve)
	s.Connection.Target = "default"
	s.Connection.WorkspaceID = ""
	result, err := s.Create(context.Background(), DeployRequest{TaskDefNames: []string{"conductor_foundry_integration"}, Name: "new demo", Source: ArchiveSource{Reader: bytes.NewReader(b.data), FileName: "app.zip"}, Wait: WaitPolicy{Enabled: true}})
	if err != nil || result.State != "SUCCEEDED" || b.workspaces != 1 || b.tickets != 2 || b.puts != 2 {
		t.Fatalf("create: %+v %v; workspace requests=%d tickets=%d puts=%d", result, err, b.workspaces, b.tickets, b.puts)
	}
	if s.Connection.WorkspaceID != "" {
		t.Fatal("inference modified connection settings")
	}
}
func TestUploadCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := service(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(foundry.UploadTicket{SignedURL: foundry.SignedURL{UploadURL: testurl.New(*urlutil.Origin(urlutil.HTTP, r.Host)).Storage().String(), ExpiresAt: time.Now().Add(time.Hour)}, UploadID: "token", Method: "PUT"})
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		cancel()
		<-r.Context().Done()
	})
	_, err := s.Upload(ctx, ArchiveSource{Reader: bytes.NewReader(makeZIP(t, "app.jar")), FileName: "app.zip"})
	if err == nil || fault.From(err).Exit != 130 {
		t.Fatalf("cancel: %v", err)
	}
}

func TestUploadRejectsBareJARBeforeNetwork(t *testing.T) {
	cases := []struct {
		name   string
		source ArchiveSource
	}{
		{"file", ArchiveSource{Path: filepath.Join(testutil.Root(), "fixtures/archive/app.jar")}},
		{"stdin", ArchiveSource{Reader: bytes.NewReader(makeZIP(t, "META-INF/MANIFEST.MF", "Main.class")), FileName: "stdin.zip"}},
		{"renamed with spec", ArchiveSource{Reader: bytes.NewReader(makeZIP(t, "META-INF/MANIFEST.MF", "Main.class", "build-spec.yaml")), FileName: "app.zip"}},
		{"jar without manifest", ArchiveSource{Reader: bytes.NewReader(makeZIP(t, "Main.class")), FileName: "app.JAR"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := service(t, func(http.ResponseWriter, *http.Request) { t.Error("bare JAR caused a network request") })
			_, err := s.Upload(context.Background(), tc.source)
			if err == nil || fault.From(err).Exit != 2 || !strings.Contains(err.Error(), "put the JAR inside a project ZIP") {
				t.Fatalf("bare JAR: %v", err)
			}
		})
	}
}
