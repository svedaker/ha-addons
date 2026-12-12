package climax

import (
	"encoding/json"
	"fmt"
	"math"
)

type MqttMessage struct {
	Topic   string
	Message []byte
	Retain  bool
	Err     error
}

func (ts TemperatureSensor) MqttDiscoveryMessageTemperature() MqttMessage {
	id := ts.Identify()
	topic := fmt.Sprintf("homeassistant/sensor/%s/temperature/config", id)
	payload := map[string]interface{}{
		"unique_id":           fmt.Sprintf("%s_temperature", id),
		"state_topic":         fmt.Sprintf("climax2mqtt/sensors/%s/state", id),
		"name":                "Temperature", // HA prefixes the device name: "Kök Temperature"
		"device_class":        "temperature",
		"state_class":         "measurement",
		"unit_of_measurement": "°C",
		"value_template":      "{{ value_json.temperature }}",
		"device": map[string]interface{}{
			"identifiers":  []string{id},
			"name":         ts.Name,
			"manufacturer": "Climax",
			"model":        "Temperature Sensor",
		},
	}

	jsonData, err := json.MarshalIndent(payload, "", "    ")
	if err != nil {
		return MqttMessage{topic, nil, false, err}
	}
	return MqttMessage{topic, jsonData, true, nil}
}

func (psm PowerSwitchMeter) MqttDiscoveryMessagePower() MqttMessage {
	id := psm.Identify()
	topic := fmt.Sprintf("homeassistant/sensor/%s/power/config", id)
	payload := map[string]interface{}{
		"unique_id":           fmt.Sprintf("%s_power", id),
		"state_topic":         fmt.Sprintf("climax2mqtt/sensors/%s/state", id),
		"name":                "Power",
		"device_class":        "power",
		"state_class":         "measurement",
		"unit_of_measurement": "W",
		"value_template":      "{{ value_json.power }}",
		"device": map[string]interface{}{
			"identifiers":  []string{id},
			"name":         psm.Name,
			"manufacturer": "Climax",
			"model":        "Power Switch Meter",
		},
	}

	jsonData, err := json.MarshalIndent(payload, "", "    ")
	if err != nil {
		return MqttMessage{topic, nil, false, err}
	}
	return MqttMessage{topic, jsonData, true, nil}
}

func (psm PowerSwitchMeter) MqttDiscoveryMessageSwitch() MqttMessage {
	id := psm.Identify()
	topic := fmt.Sprintf("homeassistant/switch/%s/power_switch/config", id)
	payload := map[string]interface{}{
		"unique_id":      fmt.Sprintf("%s_power_switch", id),
		"command_topic":  fmt.Sprintf("climax2mqtt/switches/%s/set", id),
		"state_topic":    fmt.Sprintf("climax2mqtt/sensors/%s/state", id),
		"name":           "Power Switch",
		"payload_on":     "ON",
		"payload_off":    "OFF",
		"state_on":       "ON",
		"state_off":      "OFF",
		"value_template": "{{ value_json.power_state }}",
		"device": map[string]interface{}{
			"identifiers":  []string{id},
			"name":         psm.Name,
			"manufacturer": "Climax",
			"model":        "Power Switch Meter",
		},
	}

	// Marshaling the payload into JSON format
	jsonData, err := json.MarshalIndent(payload, "", "    ")
	if err != nil {
		return MqttMessage{topic, nil, false, err}
	}
	return MqttMessage{topic, jsonData, true, nil}
}

func (psm PowerSwitchMeter) MqttDiscoveryMessageEnergy() MqttMessage {
	id := psm.Identify()
	topic := fmt.Sprintf("homeassistant/sensor/%s/energy/config", id)
	payload := map[string]interface{}{
		"unique_id":           fmt.Sprintf("%s_energy", id),
		"state_topic":         fmt.Sprintf("climax2mqtt/sensors/%s/state", id),
		"name":                "Energy Usage",
		"device_class":        "energy",
		"state_class":         "total_increasing",
		"unit_of_measurement": "kWh",
		"value_template":      "{{ value_json.energy }}",
		"icon":                "mdi:counter",
		"device": map[string]interface{}{
			"identifiers":  []string{id},
			"name":         psm.Name,
			"manufacturer": "Climax",
			"model":        "Power Switch Meter",
		},
	}

	jsonData, err := json.MarshalIndent(payload, "", "    ")
	if err != nil {
		return MqttMessage{"", nil, false, err}
	}
	return MqttMessage{topic, jsonData, true, nil}
}

func (ts TemperatureSensor) MqttUpdateValueMessage() MqttMessage {
	id := ts.Identify()
	topic := fmt.Sprintf("climax2mqtt/sensors/%s/state", id)

	// The key is always present, as null when the sensor is out of order: an
	// out-of-order sensor has an empty status that would otherwise parse to a
	// bogus 0 °C, and a missing key would be a template error in HA. null
	// renders as "None", which HA MQTT treats as unknown.
	payload := map[string]interface{}{
		"temperature": nil,
	}
	if ts.IsOperational() {
		payload["temperature"] = ts.Temperature
	}

	// Serialize the payload to JSON
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return MqttMessage{topic, nil, false, fmt.Errorf("error serializing temperature update to JSON: %w", err)}
	}

	return MqttMessage{topic, jsonData, false, nil}
}

// MqttUnregisterMessage clears a retained MQTT discovery config topic for the
// given domain ("climate", "sensor", ...) and id, removing the entity from
// Home Assistant. An empty payload on a retained topic clears the retained
// message, which is the standard MQTT discovery removal mechanism — without
// it, a device whose rules/config disappear from the panel would keep its
// entity (with stale state) forever, since nothing else ever republishes to
// that topic.
func MqttUnregisterMessage(domain string, id string) MqttMessage {
	topic := fmt.Sprintf("homeassistant/%s/%s/config", domain, id)
	return MqttMessage{topic, []byte{}, true, nil}
}

func (t Thermostat) MqttDiscoveryMessageClimate() MqttMessage {
	id := t.Identify()
	topic := fmt.Sprintf("homeassistant/climate/%s/config", id)
	stateTopic := fmt.Sprintf("climax2mqtt/sensors/%s/state", id)
	payload := map[string]interface{}{
		"unique_id":                       fmt.Sprintf("%s_climate", id),
		"name":                            nil, // entity takes the device name ("Kök", not "Kök Kök")
		"temperature_unit":                "C",
		"modes":                           []string{"heat"}, // the panel rules only switch heating on/off; it cannot cool
		"mode_state_topic":                stateTopic,
		"mode_state_template":             "{{ value_json.mode }}",
		"current_temperature_topic":       stateTopic,
		"current_temperature_template":    "{{ value_json.current_temperature }}",
		"temperature_low_state_topic":     stateTopic,
		"temperature_low_state_template":  "{{ value_json.target_temperature_low }}",
		"temperature_high_state_topic":    stateTopic,
		"temperature_high_state_template": "{{ value_json.target_temperature_high }}",
		// Changing a threshold in HA rewrites that rule on the panel; see
		// ClimaxConfig.SetThermostatThreshold.
		"temperature_low_command_topic":  ThermostatCommandTopic(id, ThermostatLowCommand),
		"temperature_high_command_topic": ThermostatCommandTopic(id, ThermostatHighCommand),
		"precision":                      0.1,
		"temp_step":                      0.5,
		// HA defaults to 7-35 °C, which would clamp outdoor bands like -7/-4 °C.
		"min_temp": ThermostatMinTemp,
		"max_temp": ThermostatMaxTemp,
		"device": map[string]interface{}{
			"identifiers":  []string{id},
			"name":         t.Name,
			"manufacturer": "Climax",
			"model":        "Home Automation Thermostat",
		},
	}

	jsonData, err := json.MarshalIndent(payload, "", "    ")
	if err != nil {
		return MqttMessage{topic, nil, false, err}
	}
	return MqttMessage{topic, jsonData, true, nil}
}

func (t Thermostat) MqttUpdateValueMessage() MqttMessage {
	id := t.Identify()
	topic := fmt.Sprintf("climax2mqtt/sensors/%s/state", id)

	// current_temperature is always present, even as null, so
	// current_temperature_template's "{{ value_json.current_temperature }}"
	// never hits an undefined key (which would be a template error, not just
	// an empty/unknown value) when the sensor is out of order.
	payload := map[string]interface{}{
		"mode":                    "heat",
		"target_temperature_low":  t.Band.Low,
		"target_temperature_high": t.Band.High,
		"current_temperature":     nil,
	}
	if t.HasCurrentTemp {
		payload["current_temperature"] = t.CurrentTemp
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return MqttMessage{"", nil, false, fmt.Errorf("error serializing thermostat state update to JSON: %w", err)}
	}

	return MqttMessage{topic, jsonData, false, nil}
}

func (psm PowerSwitchMeter) MqttUpdateValueMessage() MqttMessage {
	id := psm.Identify()
	topic := fmt.Sprintf("climax2mqtt/sensors/%s/state", id)

	// Out of order: publish null for every value instead of the 0/OFF an empty
	// status would parse to. energy is a total_increasing sensor, so a bogus 0
	// would make HA treat it as a meter reset and double-count the next real
	// reading. Keys stay present so the value templates never hit undefined.
	payload := map[string]interface{}{
		"power_state": nil,
		"power":       nil,
		"energy":      nil,
	}
	if psm.IsOperational() {
		onOffState := "OFF"
		if psm.OnOff {
			onOffState = "ON"
		}
		payload["power_state"] = onOffState
		payload["power"] = math.Max(psm.Power, 0)
		payload["energy"] = psm.Energy
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return MqttMessage{"", nil, false, fmt.Errorf("error serializing power switch meter state update to JSON: %w", err)}
	}

	return MqttMessage{topic, jsonData, false, nil}
}

// Thermostat command topics: climax2mqtt/climate/<thermostat id>/<command>/set.
const (
	ThermostatLowCommand  = "target_low"
	ThermostatHighCommand = "target_high"

	// ThermostatCommandSubscription matches every thermostat command topic.
	ThermostatCommandSubscription = "climax2mqtt/climate/+/+/set"
)

func ThermostatCommandTopic(id string, command string) string {
	return fmt.Sprintf("climax2mqtt/climate/%s/%s/set", id, command)
}

// AvailabilityTopic is the add-on's own LWT status topic ("online"/"offline").
const AvailabilityTopic = "climax2mqtt/status"

// OnlineTopic carries a device's Online state: "ON" while the panel reports
// it in order, "OFF" while it is out of order.
func OnlineTopic(id string) string {
	return fmt.Sprintf("climax2mqtt/sensors/%s/online", id)
}

// onlineDiscoveryMessage registers the diagnostic Online binary_sensor on the
// same HA device as the device's other entities. Its last_changed in HA is
// when the device stopped (or started) reporting, i.e. "last seen".
func onlineDiscoveryMessage(id string, deviceName string, model string) MqttMessage {
	topic := fmt.Sprintf("homeassistant/binary_sensor/%s/online/config", id)
	payload := map[string]interface{}{
		"unique_id":       fmt.Sprintf("%s_online", id),
		"name":            "Online",
		"device_class":    "connectivity",
		"entity_category": "diagnostic",
		"state_topic":     OnlineTopic(id),
		"payload_on":      "ON",
		"payload_off":     "OFF",
		// The state is retained, so without this a stopped add-on would
		// leave a stale "ON"; with it HA shows unavailable instead.
		"availability_topic":    AvailabilityTopic,
		"payload_available":     "online",
		"payload_not_available": "offline",
		"device": map[string]interface{}{
			"identifiers":  []string{id},
			"name":         deviceName,
			"manufacturer": "Climax",
			"model":        model,
		},
	}

	jsonData, err := json.MarshalIndent(payload, "", "    ")
	if err != nil {
		return MqttMessage{topic, nil, false, err}
	}
	return MqttMessage{topic, jsonData, true, nil}
}

func (ts TemperatureSensor) MqttDiscoveryMessageOnline() MqttMessage {
	return onlineDiscoveryMessage(ts.Identify(), ts.Name, "Temperature Sensor")
}

func (psm PowerSwitchMeter) MqttDiscoveryMessageOnline() MqttMessage {
	return onlineDiscoveryMessage(psm.Identify(), psm.Name, "Power Switch Meter")
}

// MqttOnlineMessage is the Online state. It is only sent when the condition
// changes, and retained so HA has it right after a restart instead of
// "unknown" until the next change, which could be days away.
func MqttOnlineMessage(id string, online bool) MqttMessage {
	state := "OFF"
	if online {
		state = "ON"
	}
	return MqttMessage{OnlineTopic(id), []byte(state), true, nil}
}
