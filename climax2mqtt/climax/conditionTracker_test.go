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
		return tracker.Observe(device)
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
	msg := tracker.Observe(sensorWith(0, ""))
	if !strings.Contains(msg, "is out of order; no reading since the add-on started") {
		t.Errorf("unexpected message %q", msg)
	}
	if msg := tracker.Observe(sensorWith(0, "")); msg != "" {
		t.Errorf("second poll should be silent, got %q", msg)
	}
}

func TestConditionTracker_IgnoresThermostats(t *testing.T) {
	tracker := NewConditionTracker()
	if msg := tracker.Observe(Thermostat{}); msg != "" {
		t.Errorf("thermostats are synthetic and not tracked, got %q", msg)
	}
}
