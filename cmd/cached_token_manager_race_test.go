package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/conductor-sdk/conductor-go/sdk/settings"
	"gopkg.in/yaml.v3"
)

func TestConcurrentTokenRefresh(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/api/token" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"refreshed-token"}`))
	}))
	t.Cleanup(server.Close)
	httpSettings := settings.NewHttpSettings(server.URL + "/api")
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	manager := NewCachedTokenManager("test-key", "test-secret", "expired-token", 1, configPath, httpSettings)
	start := make(chan struct{})
	var group sync.WaitGroup
	for range 16 {
		group.Go(func() {
			<-start
			got, err := manager.RefreshToken(httpSettings, server.Client())
			if err != nil || got != "refreshed-token" {
				t.Errorf("RefreshToken() = %q, %v", got, err)
			}
		})
	}
	close(start)
	group.Wait()
	if got := requests.Load(); got != 1 {
		t.Errorf("concurrent callers made %d token requests, want 1", got)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Token  string `yaml:"cached-token"`
		Expiry int64  `yaml:"cached-token-expiry"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if config.Token != "refreshed-token" || config.Expiry != noExpiry {
		t.Fatalf("incorrect persisted token: %+v", config)
	}
}
