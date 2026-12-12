package climax

import (
	"encoding/json"
	"testing"
)

// decodeState unmarshals an update message and checks every expected key is
// present (as a value or null), since HA's value templates fail on missing keys.
func decodeState(t *testing.T, msg MqttMessage, keys ...string) map[string]interface{} {
	t.Helper()
	if msg.Err != nil {
		t.Fatal(msg.Err)
	}
	if msg.Retain {
		t.Error("state messages should not be retained")
	}
	var state map[string]interface{}
	if err := json.Unmarshal(msg.Message, &state); err != nil {
		t.Fatalf("invalid JSON %s: %v", msg.Message, err)
	}
	for _, key := range keys {
		if _, present := state[key]; !present {
			t.Errorf("key %q missing from %s", key, msg.Message)
		}
	}
	return state
}

func TestTemperatureSensorUpdate_Operational(t *testing.T) {
	sensor := TemperatureSensor{Device: Device{Id: "ZB:7b1c01", Cond: 1}, Temperature: 1.06}
	msg := sensor.MqttUpdateValueMessage()

	if msg.Topic != "climax2mqtt/sensors/ZB7b1c01/state" {
		t.Errorf("unexpected topic %s", msg.Topic)
	}
	state := decodeState(t, msg, "temperature")
	if got, _ := state["temperature"].(float64); float32(got) != 1.06 {
		t.Errorf("expected temperature 1.06, got %v", state["temperature"])
	}
}

func TestTemperatureSensorUpdate_OutOfOrderPublishesNull(t *testing.T) {
	sensor := TemperatureSensor{Device: Device{Id: "ZB:445001", Cond: 0}, Temperature: 0}
	state := decodeState(t, sensor.MqttUpdateValueMessage(), "temperature")

	if state["temperature"] != nil {
		t.Errorf("expected null temperature for out-of-order sensor, got %v", state["temperature"])
	}
}

func TestPowerSwitchMeterUpdate_Operational(t *testing.T) {
	meter := PowerSwitchMeter{Device: Device{Id: "ZB:654c01", Cond: 1}, OnOff: true, Power: -0.5, Energy: 3.25}
	state := decodeState(t, meter.MqttUpdateValueMessage(), "power_state", "power", "energy")

	if state["power_state"] != "ON" {
		t.Errorf("expected power_state ON, got %v", state["power_state"])
	}
	if state["power"] != 0.0 {
		t.Errorf("expected negative power clamped to 0, got %v", state["power"])
	}
	if state["energy"] != 3.25 {
		t.Errorf("expected energy 3.25, got %v", state["energy"])
	}
}

func TestPowerSwitchMeterUpdate_OutOfOrderPublishesNull(t *testing.T) {
	meter := PowerSwitchMeter{Device: Device{Id: "ZB:654c01", Cond: 0}}
	state := decodeState(t, meter.MqttUpdateValueMessage(), "power_state", "power", "energy")

	for _, key := range []string{"power_state", "power", "energy"} {
		if state[key] != nil {
			t.Errorf("expected null %s for out-of-order meter (a 0 energy would look like a meter reset in HA), got %v", key, state[key])
		}
	}
}

func TestThermostatUpdate_OutOfOrderPublishesNullCurrentTemperature(t *testing.T) {
	thermostat := Thermostat{Band: ThermostatBand{Area: 1, Zone: 6, Group: 1, Low: 20, High: 22}, HasCurrentTemp: false}
	state := decodeState(t, thermostat.MqttUpdateValueMessage(), "mode", "current_temperature", "target_temperature_low", "target_temperature_high")

	if state["current_temperature"] != nil {
		t.Errorf("expected null current_temperature, got %v", state["current_temperature"])
	}
	if state["target_temperature_low"] != 20.0 || state["target_temperature_high"] != 22.0 {
		t.Errorf("unexpected targets %v / %v", state["target_temperature_low"], state["target_temperature_high"])
	}
}

func TestThermostatDiscovery_UsesDeviceNameAndWideTemperatureRange(t *testing.T) {
	thermostat := Thermostat{Band: ThermostatBand{Area: 1, Zone: 1, Group: 2, Low: -7, High: -4}, Name: "Vardagsrum"}
	msg := thermostat.MqttDiscoveryMessageClimate()
	if msg.Err != nil {
		t.Fatal(msg.Err)
	}
	var config map[string]interface{}
	if err := json.Unmarshal(msg.Message, &config); err != nil {
		t.Fatal(err)
	}
	if name, present := config["name"]; !present || name != nil {
		t.Errorf("expected \"name\": null so HA shows only the device name, got %v (present=%t)", name, present)
	}
	minTemp, _ := config["min_temp"].(float64)
	maxTemp, _ := config["max_temp"].(float64)
	if minTemp > float64(thermostat.Band.Low) || maxTemp < float64(thermostat.Band.High) {
		t.Errorf("band %v..%v must fit inside min/max %v..%v", thermostat.Band.Low, thermostat.Band.High, minTemp, maxTemp)
	}
}

func TestThermostat_IsHeatOnly(t *testing.T) {
	thermostat := Thermostat{Band: ThermostatBand{Area: 1, Zone: 1, Group: 2, Low: -7, High: -4}, Name: "Vardagsrum"}

	var discovery map[string]interface{}
	if err := json.Unmarshal(thermostat.MqttDiscoveryMessageClimate().Message, &discovery); err != nil {
		t.Fatal(err)
	}
	modes, _ := discovery["modes"].([]interface{})
	if len(modes) != 1 || modes[0] != "heat" {
		t.Errorf("expected modes [heat] (the panel cannot cool), got %v", discovery["modes"])
	}

	state := decodeState(t, thermostat.MqttUpdateValueMessage(), "mode")
	if state["mode"] != "heat" {
		t.Errorf("expected mode heat, got %v", state["mode"])
	}
}

func TestThermostatDiscovery_HasCommandTopics(t *testing.T) {
	thermostat := Thermostat{Band: ThermostatBand{Area: 1, Zone: 1, Group: 2, Low: -6, High: -4}, Name: "Vardagsrum"}
	var discovery map[string]interface{}
	if err := json.Unmarshal(thermostat.MqttDiscoveryMessageClimate().Message, &discovery); err != nil {
		t.Fatal(err)
	}
	if got := discovery["temperature_low_command_topic"]; got != "climax2mqtt/climate/ha_thermostat_a1z1g2/target_low/set" {
		t.Errorf("unexpected low command topic %v", got)
	}
	if got := discovery["temperature_high_command_topic"]; got != "climax2mqtt/climate/ha_thermostat_a1z1g2/target_high/set" {
		t.Errorf("unexpected high command topic %v", got)
	}
}

func TestDiscoveryNamesDoNotRepeatDeviceName(t *testing.T) {
	sensor := TemperatureSensor{Device: Device{Id: "ZB:7b1c01", Name: "Vardagsrum"}}
	meter := PowerSwitchMeter{Device: Device{Id: "ZB:b02a01", Name: "Element 5"}}
	cases := map[string]MqttMessage{
		"Temperature":  sensor.MqttDiscoveryMessageTemperature(),
		"Power":        meter.MqttDiscoveryMessagePower(),
		"Power Switch": meter.MqttDiscoveryMessageSwitch(),
		"Energy Usage": meter.MqttDiscoveryMessageEnergy(),
	}
	for want, msg := range cases {
		var config map[string]interface{}
		if err := json.Unmarshal(msg.Message, &config); err != nil {
			t.Fatal(err)
		}
		if config["name"] != want {
			t.Errorf("%s: entity name %v should not include the device name (HA adds it)", msg.Topic, config["name"])
		}
	}
}

func TestOnlineDiscovery_IsDiagnosticConnectivityOnTheSameDevice(t *testing.T) {
	sensor := TemperatureSensor{Device: Device{Id: "ZB:445001", Name: "Kök"}}
	msg := sensor.MqttDiscoveryMessageOnline()
	if msg.Err != nil || !msg.Retain {
		t.Fatalf("discovery should be retained without error: %+v", msg)
	}
	if msg.Topic != "homeassistant/binary_sensor/ZB445001/online/config" {
		t.Errorf("unexpected topic %s", msg.Topic)
	}
	var config map[string]interface{}
	if err := json.Unmarshal(msg.Message, &config); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"device_class":       "connectivity",
		"entity_category":    "diagnostic",
		"name":               "Online",
		"state_topic":        "climax2mqtt/sensors/ZB445001/online",
		"availability_topic": AvailabilityTopic,
	} {
		if config[key] != want {
			t.Errorf("%s = %v, want %q", key, config[key], want)
		}
	}
	// Same identifiers as the temperature entity, so HA puts both on one device.
	ids := config["device"].(map[string]interface{})["identifiers"].([]interface{})
	if len(ids) != 1 || ids[0] != sensor.Identify() {
		t.Errorf("device identifiers = %v, want [%s]", ids, sensor.Identify())
	}
}

func TestOnlineState_IsRetainedOnOff(t *testing.T) {
	for online, want := range map[bool]string{true: "ON", false: "OFF"} {
		msg := MqttOnlineMessage("ZB445001", online)
		if string(msg.Message) != want || !msg.Retain {
			t.Errorf("online=%v: got %q retained=%v, want %q retained", online, msg.Message, msg.Retain, want)
		}
	}
}
