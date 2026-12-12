package climax

import (
	"strings"
	"testing"
	"time"
)

func sensorWith(cond uint8, status string) TemperatureSensor {
	return TemperatureSensor{Device: Device{Id: "ZB:445001", Name: "Kök", Cond: cond, Status: status}}
}

func TestConditionTracker_LogsOnlyChangesWithLastValue(t *testing.T) {
	clock := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	tracker := NewConditionTracker()
	tracker.now = func() time.Time { return clock }
	step := func(d time.Duration, device DeviceInterface) string {
		clock = clock.Add(d)
		return tracker.Observe(device).Message
	}

	if msg := step(0, sensorWith(1, "6.68 °C")); msg != "" {
		t.Errorf("first sighting of a working device should be silent, got %q", msg)
	}
	if msg := step(10*time.Second, sensorWith(1, "6.68 °C")); msg != "" {
		t.Errorf("unchanged working device should be silent, got %q", msg)
	}
	if msg := step(10*time.Minute, sensorWith(1, "6.50 °C")); msg != "" {
		t.Errorf("a new value is not a condition change, got %q", msg)
	}

	msg := step(time.Hour, sensorWith(0, ""))
	for _, want := range []string{"Kök (ZB445001) went out of order", `"6.50 °C"`, "2026-12-12 08:10:10"} {
		if !strings.Contains(msg, want) {
			t.Errorf("out-of-order message %q should contain %q", msg, want)
		}
	}
	for i := 0; i < 5; i++ {
		if msg := step(10*time.Second, sensorWith(0, "")); msg != "" {
			t.Errorf("still out of order should be silent, got %q", msg)
		}
	}

	msg = step(30*time.Minute, sensorWith(1, "5.10 °C"))
	for _, want := range []string{"back in order", `"5.10 °C"`, "out of order since 2026-12-12 09:10:10", "30m50s"} {
		if !strings.Contains(msg, want) {
			t.Errorf("back-in-order message %q should contain %q", msg, want)
		}
	}
}

func TestConditionTracker_OutOfOrderAtStart(t *testing.T) {
	tracker := NewConditionTracker()
	msg := tracker.Observe(sensorWith(0, "")).Message
	if !strings.Contains(msg, "is out of order; no reading since the add-on started") {
		t.Errorf("unexpected message %q", msg)
	}
	if msg := tracker.Observe(sensorWith(0, "")).Message; msg != "" {
		t.Errorf("second poll should be silent, got %q", msg)
	}
}

func TestConditionTracker_IgnoresThermostats(t *testing.T) {
	tracker := NewConditionTracker()
	if msg := tracker.Observe(Thermostat{}).Message; msg != "" {
		t.Errorf("thermostats are synthetic and not tracked, got %q", msg)
	}
}

func TestDisplayNameFallsBackForUnnamedDevices(t *testing.T) {
	if got := (Device{}).DisplayName(); got != "unnamed" {
		t.Errorf("DisplayName() = %q, want %q", got, "unnamed")
	}
	if got := (Device{Name: "Kök"}).DisplayName(); got != "Kök" {
		t.Errorf("DisplayName() = %q, want %q", got, "Kök")
	}
}

func TestConditionTracker_ChangedOnlyOnFirstSightingAndTransitions(t *testing.T) {
	tracker := NewConditionTracker()
	steps := []struct {
		cond            uint8
		status          string
		wantChanged     bool
		wantOperational bool
	}{
		{1, "6.68 °C", true, true},  // first sighting: HA needs a first Online state
		{1, "6.68 °C", false, true}, // nothing new
		{1, "6.50 °C", false, true}, // a new value is not a condition change
		{0, "", true, false},        // went out of order
		{0, "", false, false},       // still out of order
		{1, "6.40 °C", true, true},  // back in order
	}
	for i, s := range steps {
		got := tracker.Observe(sensorWith(s.cond, s.status))
		if got.Changed != s.wantChanged || got.Operational != s.wantOperational {
			t.Errorf("step %d: got Changed=%v Operational=%v, want %v/%v",
				i, got.Changed, got.Operational, s.wantChanged, s.wantOperational)
		}
	}
	if got := tracker.Observe(Thermostat{}); got.Changed {
		t.Error("thermostats are not tracked and should never report a change")
	}
}

func TestConditionTracker_FirstSightingOutOfOrderIsAChange(t *testing.T) {
	got := NewConditionTracker().Observe(sensorWith(0, ""))
	if !got.Changed || got.Operational {
		t.Errorf("got Changed=%v Operational=%v, want true/false", got.Changed, got.Operational)
	}
}
