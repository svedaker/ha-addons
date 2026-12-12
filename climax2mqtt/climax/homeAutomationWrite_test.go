package climax

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeHaPanel stores the Home Automation form like the real panel: haGet
// returns it, haPost replaces it with the posted fields.
type fakeHaPanel struct {
	mu          sync.Mutex
	form        map[string]interface{}
	posts       []map[string]string
	ignorePosts bool // answer result=1 but keep the old form
}

func newFakeHaPanel(t *testing.T) (*fakeHaPanel, *httptest.Server) {
	t.Helper()
	body, err := os.ReadFile("testdata/haGet_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var sample struct {
		Forms struct {
			HaForm map[string]interface{} `json:"haform"`
		} `json:"forms"`
	}
	if err := json.Unmarshal(body, &sample); err != nil {
		t.Fatal(err)
	}
	panel := &fakeHaPanel{form: sample.Forms.HaForm}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panel.mu.Lock()
		defer panel.mu.Unlock()
		switch r.URL.Path {
		case "/action/haGet":
			json.NewEncoder(w).Encode(map[string]interface{}{"forms": map[string]interface{}{"haform": panel.form}})
		case "/action/haPost":
			if err := r.ParseForm(); err != nil {
				t.Errorf("haPost body is not a valid form: %v", err)
			}
			posted := map[string]string{}
			for key := range r.PostForm {
				posted[key] = r.PostForm.Get(key)
			}
			panel.posts = append(panel.posts, posted)
			if !panel.ignorePosts {
				for key, value := range posted {
					panel.form[key] = value
				}
			}
			fmt.Fprint(w, `{"result": 1, "message": "Updated successfully."}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return panel, server
}

func (p *fakeHaPanel) postCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.posts)
}

func TestSetThermostatThreshold_ChangesOnlyThatRule(t *testing.T) {
	panel, server := newFakeHaPanel(t)
	before := map[string]interface{}{}
	for key, value := range panel.form {
		before[key] = value
	}

	cfg := ClimaxConfig{BaseUrl: server.URL}
	if err := cfg.SetThermostatThreshold(1, 1, 2, LowThreshold, -6); err != nil {
		t.Fatalf("expected the write to succeed, got %v", err)
	}

	if panel.postCount() != 1 {
		t.Fatalf("expected one haPost, got %d", panel.postCount())
	}
	posted := panel.posts[0]
	if len(posted) != 2*haRuleSlots {
		t.Errorf("expected all %d rule/exec fields to be posted, got %d", 2*haRuleSlots, len(posted))
	}
	for key, value := range posted {
		if key == "rule1" {
			continue
		}
		if fmt.Sprint(before[key]) != value {
			t.Errorf("%s changed from %q to %q; only rule1 should change", key, before[key], value)
		}
	}
	if posted["rule1"] != "a1z1.temp<=-600" {
		t.Errorf("expected rule1 a1z1.temp<=-600, got %q", posted["rule1"])
	}
	// exec values contain '&' and '=' and must survive form encoding.
	if posted["exec1"] != "g=2&sw=on" {
		t.Errorf("exec1 mangled by encoding: %q", posted["exec1"])
	}
}

func TestSetThermostatThreshold_HighThreshold(t *testing.T) {
	panel, server := newFakeHaPanel(t)
	cfg := ClimaxConfig{BaseUrl: server.URL}

	if err := cfg.SetThermostatThreshold(1, 6, 1, HighThreshold, 22.5); err != nil {
		t.Fatal(err)
	}
	if got := panel.posts[0]["rule4"]; got != "a1z6.temp>=2250" {
		t.Errorf("expected rule4 a1z6.temp>=2250, got %q", got)
	}
}

func TestSetThermostatThreshold_RefusesUnsafeWrites(t *testing.T) {
	cases := []struct {
		name     string
		operator string
		celsius  float64
		mutate   func(p *fakeHaPanel)
		wantErr  string
	}{
		{name: "low not below high", operator: LowThreshold, celsius: -4, wantErr: "must be below"},
		{name: "high not above low", operator: HighThreshold, celsius: -8, wantErr: "must be below"},
		{name: "below range", operator: LowThreshold, celsius: -31, wantErr: "outside"},
		{name: "above range", operator: HighThreshold, celsius: 41, wantErr: "outside"},
		{name: "unknown operator", operator: "==", celsius: 0, wantErr: "unknown"},
		{
			name: "incomplete form", operator: LowThreshold, celsius: -6,
			mutate:  func(p *fakeHaPanel) { delete(p.form, "rule57") },
			wantErr: "rule57 missing",
		},
		{
			name: "duplicate low rule", operator: LowThreshold, celsius: -6,
			mutate: func(p *fakeHaPanel) {
				p.form["rule10"] = "a1z1.temp<=-900"
				p.form["exec10"] = "g=2&sw=on"
			},
			wantErr: "exactly one",
		},
		{
			name: "no matching band", operator: LowThreshold, celsius: -6,
			mutate:  func(p *fakeHaPanel) { p.form["rule1"] = "" },
			wantErr: "exactly one",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			panel, server := newFakeHaPanel(t)
			if tc.mutate != nil {
				tc.mutate(panel)
			}
			cfg := ClimaxConfig{BaseUrl: server.URL}
			err := cfg.SetThermostatThreshold(1, 1, 2, tc.operator, tc.celsius)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got %v", tc.wantErr, err)
			}
			if panel.postCount() != 0 {
				t.Errorf("an unsafe write must not reach the panel, got %d haPost", panel.postCount())
			}
		})
	}
}

func TestSetThermostatThreshold_UnchangedValueIsNotWritten(t *testing.T) {
	panel, server := newFakeHaPanel(t)
	cfg := ClimaxConfig{BaseUrl: server.URL}

	if err := cfg.SetThermostatThreshold(1, 1, 2, LowThreshold, -7); err != nil {
		t.Fatal(err)
	}
	if panel.postCount() != 0 {
		t.Errorf("expected no haPost for an unchanged value, got %d", panel.postCount())
	}
}

func TestSetThermostatThreshold_DetectsWriteThePanelIgnored(t *testing.T) {
	panel, server := newFakeHaPanel(t)
	panel.ignorePosts = true
	cfg := ClimaxConfig{BaseUrl: server.URL}

	err := cfg.SetThermostatThreshold(1, 1, 2, LowThreshold, -6)
	if err == nil || !strings.Contains(err.Error(), "panel stored") {
		t.Errorf("expected the read-back check to fail, got %v", err)
	}
}

func TestFormatRule(t *testing.T) {
	cases := map[float64]string{-6: "a1z1.temp<=-600", -6.5: "a1z1.temp<=-650", 20.25: "a1z1.temp<=2025", 0: "a1z1.temp<=0"}
	for celsius, want := range cases {
		if got := formatRule(1, 1, LowThreshold, celsius); got != want {
			t.Errorf("formatRule(%v) = %q, want %q", celsius, got, want)
		}
	}
}

func TestParseThermostatId(t *testing.T) {
	area, zone, group, err := ParseThermostatId("ha_thermostat_a1z6g1")
	if err != nil || area != 1 || zone != 6 || group != 1 {
		t.Errorf("got %d/%d/%d, %v", area, zone, group, err)
	}
	for _, bad := range []string{"", "ZB445001", "ha_thermostat_a1z6", "ha_thermostat_a1z6g1x", "ha_thermostat_a1z6g1/../x"} {
		if _, _, _, err := ParseThermostatId(bad); err == nil {
			t.Errorf("expected %q to be rejected", bad)
		}
	}
}

func TestSetThermostatThreshold_RefusalsAreMarkedPermanent(t *testing.T) {
	_, server := newFakeHaPanel(t)
	cfg := ClimaxConfig{BaseUrl: server.URL}
	err := cfg.SetThermostatThreshold(1, 1, 2, LowThreshold, -4)
	if !errors.Is(err, ErrThresholdRejected) {
		t.Errorf("expected ErrThresholdRejected, got %v", err)
	}
}

func TestSetThermostatThreshold_PanelDownIsNotMarkedPermanent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	cfg := ClimaxConfig{BaseUrl: server.URL}
	err := cfg.SetThermostatThreshold(1, 1, 2, LowThreshold, -6)
	if err == nil || errors.Is(err, ErrThresholdRejected) {
		t.Errorf("an unreachable panel is temporary and should be retried, got %v", err)
	}
}
