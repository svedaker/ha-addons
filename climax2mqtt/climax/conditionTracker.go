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

// DisplayName is the panel name, or "unnamed" for devices without one.
func (t Device) DisplayName() string {
	if t.Name == "" {
		return "unnamed"
	}
	return t.Name
}
func (t Device) StatusText() string { return t.Status }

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

// ConditionChange is what Observe learned about a device on this poll.
type ConditionChange struct {
	// Message is a log line when the condition changed, "" otherwise.
	Message string
	// Changed is true when HA's Online sensor needs a new state: the first
	// time the device is seen, and whenever it goes out of or back in order.
	Changed bool
	// Operational is the device's condition on this poll.
	Operational bool
}

// Observe records the device's current condition and reports whether it
// changed since the previous poll. Devices that are not tracked (synthetic
// ones such as Thermostat) always return the zero ConditionChange.
func (c *ConditionTracker) Observe(device DeviceInterface) ConditionChange {
	reporter, ok := device.(conditionReporter)
	if !ok {
		return ConditionChange{}
	}
	operational := reporter.IsOperational()
	message, changed := c.observe(reporter, operational)
	return ConditionChange{Message: message, Changed: changed, Operational: operational}
}

func (c *ConditionTracker) observe(reporter conditionReporter, operational bool) (string, bool) {
	now := c.now()
	label := fmt.Sprintf("%s (%s)", reporter.DisplayName(), reporter.Identify())
	status := reporter.StatusText()

	previous, seen := c.devices[reporter.Identify()]
	if !seen {
		previous = &deviceCondition{operational: operational}
		c.devices[reporter.Identify()] = previous
		if !operational {
			previous.outOfOrderSince = now
			return fmt.Sprintf("%s is out of order; no reading since the add-on started", label), true
		}
		previous.lastValue, previous.lastValueAt = status, now
		return "", true
	}

	switch {
	case operational && previous.operational:
		if status != previous.lastValue {
			previous.lastValue, previous.lastValueAt = status, now
		}
		return "", false

	case !operational && previous.operational:
		previous.operational = false
		previous.outOfOrderSince = now
		if previous.lastValue == "" {
			return fmt.Sprintf("%s went out of order; no earlier reading", label), true
		}
		return fmt.Sprintf("%s went out of order; last value %q, unchanged since %s",
			label, previous.lastValue, previous.lastValueAt.Format(time.DateTime)), true

	case operational && !previous.operational:
		previous.operational = true
		since := previous.outOfOrderSince
		previous.lastValue, previous.lastValueAt = status, now
		return fmt.Sprintf("%s is back in order with %q (out of order since %s, %s)",
			label, status, since.Format(time.DateTime), now.Sub(since).Round(time.Second)), true
	}
	return "", false // still out of order: already logged when it happened
}
