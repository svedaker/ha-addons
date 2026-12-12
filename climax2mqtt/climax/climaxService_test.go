package climax

import (
	"os"
	"testing"
)

func TestParseDeviceListBody_SampleResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/deviceListGet_response.json")
	if err != nil {
		t.Fatalf("could not read testdata file: %s", err)
	}

	devices, err := parseDeviceListBody(body)
	if err != nil {
		t.Fatalf("could not parse sample response: %s", err)
	}
	if len(devices) != 8 {
		t.Fatalf("expected 8 devices, got %d", len(devices))
	}

	var kok, vardagsrum *TemperatureSensor
	for i := range devices {
		if ts, ok := devices[i].(TemperatureSensor); ok {
			switch ts.Zone {
			case 6:
				kok = &ts
			case 1:
				vardagsrum = &ts
			}
		}
	}

	if kok == nil {
		t.Fatal("expected to find the Kök temperature sensor (zone 6)")
	}
	if kok.Cond != 0 {
		t.Errorf("expected Kök sensor to be out of order (cond_ok=0), got Cond=%d", kok.Cond)
	}

	if vardagsrum == nil {
		t.Fatal("expected to find the Vardagsrum temperature sensor (zone 1)")
	}
	if vardagsrum.Cond != 1 {
		t.Errorf("expected Vardagsrum sensor to be ok (cond_ok=1), got Cond=%d", vardagsrum.Cond)
	}
	if vardagsrum.Temperature != 1.06 {
		t.Errorf("expected Vardagsrum temperature 1.06, got %f", vardagsrum.Temperature)
	}
}

// TestNewThermostats_RealSampleData ties testdata/haGet_response.json and
// testdata/deviceListGet_response.json together: Vardagsrum (zone 1) has a
// working sensor and should produce a thermostat with a current reading;
// Kök (zone 6) has the same rules but its sensor is out of order in this
// sample (cond_ok=0, e.g. a low battery) — the zone/device still exists, so
// it should still get a thermostat, just without a current reading.
func TestNewThermostats_RealSampleData(t *testing.T) {
	haBody, err := os.ReadFile("testdata/haGet_response.json")
	if err != nil {
		t.Fatalf("could not read haGet testdata: %s", err)
	}
	rules, err := parseHaGetBody(haBody)
	if err != nil {
		t.Fatalf("could not parse haGet testdata: %s", err)
	}

	deviceBody, err := os.ReadFile("testdata/deviceListGet_response.json")
	if err != nil {
		t.Fatalf("could not read deviceListGet testdata: %s", err)
	}
	devices, err := parseDeviceListBody(deviceBody)
	if err != nil {
		t.Fatalf("could not parse deviceListGet testdata: %s", err)
	}

	thermostats := NewThermostats(rules, devices)
	if len(thermostats) != 2 {
		t.Fatalf("expected 2 thermostats, got %d", len(thermostats))
	}

	byZone := make(map[int]Thermostat)
	for _, th := range thermostats {
		byZone[th.Band.Zone] = th
	}

	vardagsrum, ok := byZone[1]
	if !ok {
		t.Fatal("expected a thermostat for zone 1 (Vardagsrum)")
	}
	if vardagsrum.Name != "Vardagsrum" || !vardagsrum.HasCurrentTemp || vardagsrum.CurrentTemp != 1.06 {
		t.Errorf("expected Vardagsrum with current temp 1.06, got %+v", vardagsrum)
	}

	kok, ok := byZone[6]
	if !ok {
		t.Fatal("expected a thermostat for zone 6 (Kök) even though its sensor is out of order")
	}
	if kok.Name != "Kök" || kok.HasCurrentTemp {
		t.Errorf("expected Kök with HasCurrentTemp false, got %+v", kok)
	}
}
