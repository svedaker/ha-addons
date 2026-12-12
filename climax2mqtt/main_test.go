package main

import (
	"climax/climax"
	"climax/mqttService"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// doneToken is an already-completed mqtt.Token.
type doneToken struct{}

func (doneToken) Wait() bool                     { return true }
func (doneToken) WaitTimeout(time.Duration) bool { return true }
func (doneToken) Done() <-chan struct{}          { ch := make(chan struct{}); close(ch); return ch }
func (doneToken) Error() error                   { return nil }

// recordingClient is a fake mqtt.Client that records published messages.
// Only Publish is implemented; any other method would panic on the nil
// embedded interface, which tells us if pollOnce starts using more.
type recordingClient struct {
	mqtt.Client
	mu        sync.Mutex
	published map[string][]string
}

func newRecordingClient() *recordingClient {
	return &recordingClient{published: make(map[string][]string)}
}

func (c *recordingClient) Publish(topic string, qos byte, retained bool, payload interface{}) mqtt.Token {
	c.mu.Lock()
	defer c.mu.Unlock()
	var text string
	switch p := payload.(type) {
	case string:
		text = p
	case []byte:
		text = string(p)
	}
	c.published[topic] = append(c.published[topic], text)
	return doneToken{}
}

func (c *recordingClient) messages(topic string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.published[topic]
}

// fakePanel serves the sample panel responses from climax/testdata.
func fakePanel(t *testing.T) *httptest.Server {
	t.Helper()
	deviceList, err := os.ReadFile("climax/testdata/deviceListGet_response.json")
	if err != nil {
		t.Fatal(err)
	}
	haGet, err := os.ReadFile("climax/testdata/haGet_response.json")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/action/deviceListGet":
			w.Write(deviceList)
		case "/action/haGet":
			w.Write(haGet)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestPollOnce_PanelAnswers_PublishesLastPanelResponse(t *testing.T) {
	panel := fakePanel(t)
	config := &Config{Climax: climax.ClimaxConfig{BaseUrl: panel.URL}}
	repo := climax.NewMemoryDeviceRepository()
	client := newRecordingClient()

	before := time.Now().Add(-time.Second)
	if err := pollOnce(config, &repo, client); err != nil {
		t.Fatalf("expected poll to succeed, got %v", err)
	}

	stamps := client.messages(mqttService.LastPanelResponseTopic)
	if len(stamps) != 1 {
		t.Fatalf("expected exactly one last-panel-response message, got %d", len(stamps))
	}
	stamp, err := time.Parse(time.RFC3339, stamps[0])
	if err != nil {
		t.Fatalf("timestamp %q is not RFC3339: %v", stamps[0], err)
	}
	if stamp.Before(before.Truncate(time.Second)) {
		t.Errorf("timestamp %s is older than the poll", stamp)
	}

	// Sanity check that the poll also did its normal work.
	if len(client.messages("homeassistant/sensor/ZB7b1c01/temperature/config")) != 1 {
		t.Error("expected discovery for the Vardagsrum temperature sensor")
	}
}

func TestPollOnce_PanelDown_DoesNotPublishLastPanelResponse(t *testing.T) {
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(panel.Close)

	config := &Config{Climax: climax.ClimaxConfig{BaseUrl: panel.URL}}
	repo := climax.NewMemoryDeviceRepository()
	client := newRecordingClient()

	if err := pollOnce(config, &repo, client); err == nil {
		t.Fatal("expected an error when the panel does not answer")
	}
	if got := client.messages(mqttService.LastPanelResponseTopic); len(got) != 0 {
		t.Errorf("expected no last-panel-response message when the panel is down, got %v", got)
	}
}

func TestPollOnce_RulesFetchFails_StillCountsAsPanelResponse(t *testing.T) {
	deviceList, err := os.ReadFile("climax/testdata/deviceListGet_response.json")
	if err != nil {
		t.Fatal(err)
	}
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/action/deviceListGet" {
			w.Write(deviceList)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(panel.Close)

	config := &Config{Climax: climax.ClimaxConfig{BaseUrl: panel.URL}}
	repo := climax.NewMemoryDeviceRepository()
	client := newRecordingClient()

	if err := pollOnce(config, &repo, client); err != nil {
		t.Fatalf("a failed rules fetch should not fail the poll, got %v", err)
	}
	if len(client.messages(mqttService.LastPanelResponseTopic)) != 1 {
		t.Error("the device list answered, so the panel response should still be recorded")
	}
}

func TestPollOnce_StateIsSentOnThePollAfterDiscovery(t *testing.T) {
	panel := fakePanel(t)
	config := &Config{Climax: climax.ClimaxConfig{BaseUrl: panel.URL}}
	repo := climax.NewMemoryDeviceRepository()
	client := newRecordingClient()

	const sensorConfig = "homeassistant/sensor/ZB7b1c01/temperature/config"
	const sensorState = "climax2mqtt/sensors/ZB7b1c01/state"
	const thermostatConfig = "homeassistant/climate/ha_thermostat_a1z1g2/config"
	const thermostatState = "climax2mqtt/sensors/ha_thermostat_a1z1g2/state"

	if err := pollOnce(config, &repo, client); err != nil {
		t.Fatal(err)
	}
	for _, topic := range []string{sensorConfig, thermostatConfig} {
		if len(client.messages(topic)) != 1 {
			t.Errorf("first poll: expected discovery on %s", topic)
		}
	}
	for _, topic := range []string{sensorState, thermostatState} {
		if got := client.messages(topic); len(got) != 0 {
			t.Errorf("first poll: state on %s would be lost before HA subscribes, got %v", topic, got)
		}
	}

	if err := pollOnce(config, &repo, client); err != nil {
		t.Fatal(err)
	}
	for _, topic := range []string{sensorConfig, thermostatConfig} {
		if len(client.messages(topic)) != 1 {
			t.Errorf("second poll: discovery on %s should not be repeated", topic)
		}
	}
	for _, topic := range []string{sensorState, thermostatState} {
		if len(client.messages(topic)) != 1 {
			t.Errorf("second poll: expected the first state on %s", topic)
		}
	}

	// Nothing changed on the panel, so a third poll sends no new state.
	if err := pollOnce(config, &repo, client); err != nil {
		t.Fatal(err)
	}
	if got := client.messages(thermostatState); len(got) != 1 {
		t.Errorf("third poll: unchanged thermostat should not be republished, got %d messages", len(got))
	}
}
