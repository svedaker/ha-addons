package climax

import (
	"encoding/json"
	"testing"
)

func TestDeviceJson(t *testing.T) {
	rawJson := []byte(`{"area": 1, "zone": 6, "type": 20, "type_f": "Temperature Sensor", "name": "Kök", "cond": "", "cond_ok": "1", "battery": "", "battery_ok": "1", "tamper": "", "tamper_ok": "1", "bypass": "No", "temp_bypass": "0", "rssi": "Weak, 3", "status": "6.68 °C", "id": "ZB:445001", "su": 1}`)

	var device Device
	if err := json.Unmarshal(rawJson, &device); err != nil {
		t.Fatal(err)
	}

	if device.Id != "ZB:445001" || device.Identify() != "ZB445001" {
		t.Errorf("unexpected id %q / identify %q", device.Id, device.Identify())
	}
	if device.Area != 1 || device.Zone != 6 {
		t.Errorf("expected area 1 zone 6, got area %d zone %d", device.Area, device.Zone)
	}
	if device.Type != Temperature_Sensor {
		t.Errorf("expected type %d, got %d", Temperature_Sensor, device.Type)
	}
	if device.Name != "Kök" || device.Status != "6.68 °C" {
		t.Errorf("unexpected name/status %q / %q", device.Name, device.Status)
	}
	if device.Cond != 1 || !device.IsOperational() {
		t.Errorf("expected device to be operational (cond_ok=1), got Cond=%d", device.Cond)
	}
	if device.Battery != 1 {
		t.Errorf("expected battery_ok 1, got %d", device.Battery)
	}
}

func TestDeviceIsOperational_OutOfOrder(t *testing.T) {
	device := Device{Cond: 0}
	if device.IsOperational() {
		t.Error("expected cond_ok=0 device to not be operational")
	}
}

func TestParseTemperature(t *testing.T) {
	cases := map[string]float32{
		"6.68 °C":  6.68,
		"-12.5 °C": -12.5,
		"":         0,
	}
	for status, want := range cases {
		if got := parseTemperature(status); got != want {
			t.Errorf("parseTemperature(%q) = %f, want %f", status, got, want)
		}
	}
}

func TestParsePowerSwitchMeterStatus(t *testing.T) {
	onOff, power, energy := parsePowerSwitchMeterStatus("On, 12.5W, 3.25kWh")
	if !onOff || power != 12.5 || energy != 3.25 {
		t.Errorf("got onOff=%t power=%f energy=%f", onOff, power, energy)
	}

	onOff, power, energy = parsePowerSwitchMeterStatus("")
	if onOff || power != 0 || energy != 0 {
		t.Errorf("expected zero values for empty status, got onOff=%t power=%f energy=%f", onOff, power, energy)
	}
}

func TestDeviceHistoryJson(t *testing.T) {
	rawJson := []byte(`{"datetime": "2024-03-26 08:33:46", "area": "1", "zone": "3", "name": "", "device_id": "ZB:b02a01", "key": "Active Power", "value": "0.0W" }`)

	var deviceHistory DeviceHistory
	if err := json.Unmarshal(rawJson, &deviceHistory); err != nil {
		t.Fatal(err)
	}

	if deviceHistory.Id != "ZB:b02a01" {
		t.Errorf("expected id ZB:b02a01, got %q", deviceHistory.Id)
	}
	if deviceHistory.Key != ActivePowerKey || deviceHistory.Value != "0.0W" {
		t.Errorf("unexpected key/value %q / %q", deviceHistory.Key, deviceHistory.Value)
	}
	if deviceHistory.Area != "1" || deviceHistory.Zone != "3" {
		t.Errorf("expected area 1 zone 3, got %q / %q", deviceHistory.Area, deviceHistory.Zone)
	}
	got := deviceHistory.DateTime.Format("2006-01-02 15:04:05")
	if got != "2024-03-26 08:33:46" {
		t.Errorf("expected datetime 2024-03-26 08:33:46, got %s", got)
	}
}
