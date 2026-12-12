package climax

import (
	"fmt"
	"time"
)

// conditionReporter is implemented by every real panel device (through the
// embedded Device); synthetic devices such as Thermostat are not tracked.
type conditionReporter interface {
	Identify() string
	IsOperational() bool
	DisplayName() string
	StatusText() string
}

func (t Device) DisplayName() string { return t.Name }
func (t Device) StatusText() string  { return t.Status }

type deviceCondition struct {
	operational     bool
	outOfOrderSince time.Time
	lastValue       string    // last status seen while operational
	lastValueAt     time.Time // when lastValue last changed
}

// ConditionTracker remembers whether each device was operational on the last
// poll, so going out of order or coming back is logged once instead of on
// every 10 s poll, together with the last known value.
type ConditionTracker struct {
	devices map[string]*deviceCondition
	now     func() time.Time
}

func NewConditionTracker() *ConditionTracker {
	return &ConditionTracker{devices: make(map[string]*deviceCondition), now: time.Now}
}

// Observe records the device's current condition and returns a log message
// when it changed since the previous poll, or "" when there is nothing new.
func (c *ConditionTracker) Observe(device DeviceInterface) string {
	reporter, ok := device.(conditionReporter)
	if !ok {
		return ""
	}
	now := c.now()
	label := fmt.Sprintf("%s (%s)", reporter.DisplayName(), reporter.Identify())
	operational := reporter.IsOperational()
	status := reporter.StatusText()

	previous, seen := c.devices[reporter.Identify()]
	if !seen {
		previous = &deviceCondition{operational: true}
		c.devices[reporter.Identify()] = previous
		if !operational {
			previous.operational = false
			previous.outOfOrderSince = now
			return fmt.Sprintf("%s is out of order; no reading since the add-on started", label)
		}
	}

	switch {
	case operational && previous.operational:
		if status != previous.lastValue {
			previous.lastValue, previous.lastValueAt = status, now
		}
		return ""

	case !operational && previous.operational:
		previous.operational = false
		previous.outOfOrderSince = now
		if previous.lastValue == "" {
			return fmt.Sprintf("%s went out of order; no earlier reading", label)
		}
		return fmt.Sprintf("%s went out of order; last value %q, unchanged since %s",
			label, previous.lastValue, previous.lastValueAt.Format(time.DateTime))

	case operational && !previous.operational:
		previous.operational = true
		since := previous.outOfOrderSince
		previous.lastValue, previous.lastValueAt = status, now
		return fmt.Sprintf("%s is back in order with %q (out of order since %s, %s)",
			label, status, since.Format(time.DateTime), now.Sub(since).Round(time.Second))
	}
	return "" // still out of order: already logged when it happened
}
