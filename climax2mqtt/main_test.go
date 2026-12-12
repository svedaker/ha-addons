package main

import (
	"climax/climax"
	"climax/mqttService"
	"errors"
	"fmt"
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
	if err := pollOnce(config, &repo, climax.NewConditionTracker(), client); err != nil {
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

	if err := pollOnce(config, &repo, climax.NewConditionTracker(), client); err == nil {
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

	if err := pollOnce(config, &repo, climax.NewConditionTracker(), client); err != nil {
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

	if err := pollOnce(config, &repo, climax.NewConditionTracker(), client); err != nil {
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

	if err := pollOnce(config, &repo, climax.NewConditionTracker(), client); err != nil {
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
	if err := pollOnce(config, &repo, climax.NewConditionTracker(), client); err != nil {
		t.Fatal(err)
	}
	if got := client.messages(thermostatState); len(got) != 1 {
		t.Errorf("third poll: unchanged thermostat should not be republished, got %d messages", len(got))
	}
}

type recordedThreshold struct {
	area, zone, group int
	operator          string
	celsius           float64
}

type fakeSetter struct{ calls []recordedThreshold }

func (f *fakeSetter) SetThermostatThreshold(area, zone, group int, operator string, celsius float64) error {
	f.calls = append(f.calls, recordedThreshold{area, zone, group, operator, celsius})
	return nil
}

func TestHandleThermostatCommand(t *testing.T) {
	setter := &fakeSetter{}
	low := climax.ThermostatCommandTopic("ha_thermostat_a1z1g2", climax.ThermostatLowCommand)
	high := climax.ThermostatCommandTopic("ha_thermostat_a1z6g1", climax.ThermostatHighCommand)

	if err := handleThermostatCommand(setter, low, "-6.0"); err != nil {
		t.Fatal(err)
	}
	if err := handleThermostatCommand(setter, high, " 22.5\n"); err != nil {
		t.Fatal(err)
	}
	want := []recordedThreshold{
		{1, 1, 2, climax.LowThreshold, -6},
		{1, 6, 1, climax.HighThreshold, 22.5},
	}
	if len(setter.calls) != len(want) {
		t.Fatalf("expected %d calls, got %v", len(want), setter.calls)
	}
	for i := range want {
		if setter.calls[i] != want[i] {
			t.Errorf("call %d: got %+v, want %+v", i, setter.calls[i], want[i])
		}
	}
}

func TestHandleThermostatCommand_RejectsBadInput(t *testing.T) {
	cases := map[string]string{
		"climax2mqtt/climate/ha_thermostat_a1z1g2/target_low/set":  "warm",
		"climax2mqtt/climate/ha_thermostat_a1z1g2/mode/set":        "heat",
		"climax2mqtt/climate/ZB445001/target_low/set":              "-6",
		"climax2mqtt/climate/ha_thermostat_a1z1g2/target_low":      "-6",
		"climax2mqtt/switches/ha_thermostat_a1z1g2/target_low/set": "-6",
	}
	for topic, payload := range cases {
		setter := &fakeSetter{}
		if err := handleThermostatCommand(setter, topic, payload); err == nil {
			t.Errorf("expected %s=%q to be rejected", topic, payload)
		}
		if len(setter.calls) != 0 {
			t.Errorf("%s=%q must not reach the panel", topic, payload)
		}
	}
}

func TestWithRetry(t *testing.T) {
	transient := errors.New("timeout")

	calls := 0
	err := withRetry(3, 0, func() error {
		calls++
		if calls < 3 {
			return transient
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Errorf("expected success on the third try, got err=%v after %d calls", err, calls)
	}

	calls = 0
	err = withRetry(3, 0, func() error { calls++; return transient })
	if !errors.Is(err, transient) || calls != 3 {
		t.Errorf("expected to give up after 3 tries with the last error, got err=%v after %d calls", err, calls)
	}

	for _, permanent := range []error{
		fmt.Errorf("%w: low above high", climax.ErrThresholdRejected),
		fmt.Errorf("%w: bad payload", errBadCommand),
	} {
		calls = 0
		err = withRetry(3, 0, func() error { calls++; return permanent })
		if err != permanent || calls != 1 {
			t.Errorf("a permanent error must not be retried, got err=%v after %d calls", err, calls)
		}
	}
}

func TestHandleThermostatCommand_BadInputIsPermanent(t *testing.T) {
	err := handleThermostatCommand(&fakeSetter{}, "climax2mqtt/climate/ha_thermostat_a1z1g2/target_low/set", "warm")
	if !isPermanent(err) {
		t.Errorf("a bad payload should never be retried, got %v", err)
	}
}

func TestPollOnce_OnlineIsSentOnlyWhenTheConditionChanges(t *testing.T) {
	panel := fakePanel(t)
	config := &Config{Climax: climax.ClimaxConfig{BaseUrl: panel.URL}}
	repo := climax.NewMemoryDeviceRepository()
	conditions := climax.NewConditionTracker()
	client := newRecordingClient()

	const onlineConfig = "homeassistant/binary_sensor/ZB7b1c01/online/config"
	onlineState := climax.OnlineTopic("ZB7b1c01")

	for poll := 0; poll < 3; poll++ {
		if err := pollOnce(config, &repo, conditions, client); err != nil {
			t.Fatal(err)
		}
	}
	if got := client.messages(onlineConfig); len(got) != 1 {
		t.Errorf("expected one Online discovery, got %d", len(got))
	}
	// Retained, so it is not lost before HA subscribes; and sent once, so
	// last_changed in HA is when the condition changed, not the last poll.
	if got := client.messages(onlineState); len(got) != 1 || got[0] != "ON" {
		t.Errorf("expected a single ON over three unchanged polls, got %v", got)
	}
	// The smoke detector (type 11) and Hue sensor (type 74) get no HA
	// entities, so they must not leave orphaned retained Online states.
	for _, id := range []string{"ZB9f1101", "ZBd29f01"} {
		if got := client.messages(climax.OnlineTopic(id)); len(got) != 0 {
			t.Errorf("unsupported device %s should get no Online state, got %v", id, got)
		}
	}
}
