package climax

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// newPanelServer starts a fake panel that only answers when the request
// carries the expected Basic Auth credentials, like the real panel.
func newPanelServer(t *testing.T, username, password string, body []byte) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != username || pass != password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("expected Accept: application/json, got %q", r.Header.Get("Accept"))
		}
		w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestGetDevices_UsesConfiguredCredentials(t *testing.T) {
	body, err := os.ReadFile("testdata/deviceListGet_response.json")
	if err != nil {
		t.Fatal(err)
	}
	server := newPanelServer(t, "someuser", "s3cret", body)

	cfg := ClimaxConfig{BaseUrl: server.URL, Username: "someuser", Password: "s3cret"}
	devices, err := cfg.GetDevices()
	if err != nil {
		t.Fatalf("expected success with configured credentials, got %v", err)
	}
	if len(devices) == 0 {
		t.Error("expected devices from the fake panel")
	}
}

func TestGetDevices_WrongCredentialsFail(t *testing.T) {
	server := newPanelServer(t, "someuser", "s3cret", []byte(`{"senrows": []}`))

	cfg := ClimaxConfig{BaseUrl: server.URL, Username: "someuser", Password: "wrong"}
	if _, err := cfg.GetDevices(); err == nil {
		t.Error("expected an error when the panel rejects the credentials")
	}
}

func TestGetHomeAutomationRules_UsesConfiguredCredentials(t *testing.T) {
	body, err := os.ReadFile("testdata/haGet_response.json")
	if err != nil {
		t.Fatal(err)
	}
	server := newPanelServer(t, "someuser", "s3cret", body)

	cfg := ClimaxConfig{BaseUrl: server.URL, Username: "someuser", Password: "s3cret"}
	rules, err := cfg.GetHomeAutomationRules()
	if err != nil {
		t.Fatalf("expected success with configured credentials, got %v", err)
	}
	if len(rules) == 0 {
		t.Error("expected rules from the fake panel")
	}
}

func TestGetDevices_TimesOutOnHungPanel(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})

	original := httpClient
	httpClient = &http.Client{Timeout: 50 * time.Millisecond}
	t.Cleanup(func() { httpClient = original })

	cfg := ClimaxConfig{BaseUrl: server.URL}
	start := time.Now()
	if _, err := cfg.GetDevices(); err == nil {
		t.Fatal("expected a timeout error from a hung panel")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("expected the request to give up quickly, took %s", elapsed)
	}
}

func TestDefaultHttpClientHasTimeout(t *testing.T) {
	if httpClient.Timeout <= 0 {
		t.Error("the shared panel HTTP client must have a timeout")
	}
}

func TestClimaxConfigStringRedactsPassword(t *testing.T) {
	cfg := ClimaxConfig{BaseUrl: "http://panel", Username: "someuser", Password: "s3cret"}
	for _, format := range []string{"%v", "%+v", "%s"} {
		out := fmt.Sprintf(format, cfg)
		if strings.Contains(out, "s3cret") {
			t.Errorf("%s leaked the password: %s", format, out)
		}
		if !strings.Contains(out, "someuser") || !strings.Contains(out, "http://panel") {
			t.Errorf("%s should still show non-secret fields: %s", format, out)
		}
	}
}
