package climax

import (
	"os"
	"testing"
)

func TestParseHaGetBody_SampleResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/haGet_response.json")
	if err != nil {
		t.Fatalf("could not read testdata file: %s", err)
	}

	rules, err := parseHaGetBody(body)
	if err != nil {
		t.Fatalf("could not parse sample response: %s", err)
	}
	if len(rules) != 4 {
		t.Fatalf("expected 4 rules, got %d", len(rules))
	}

	bands := PairThermostatBands(rules)
	if len(bands) != 2 {
		t.Fatalf("expected 2 bands, got %d", len(bands))
	}

	byZone := make(map[int]ThermostatBand)
	for _, b := range bands {
		byZone[b.Zone] = b
	}

	if band := byZone[1]; band.Low != -7 || band.High != -4 || band.Group != 2 {
		t.Errorf("expected zone 1 band -7/-4 group 2, got %f/%f group %d", band.Low, band.High, band.Group)
	}
	if band := byZone[6]; band.Low != 20 || band.High != 22 || band.Group != 1 {
		t.Errorf("expected zone 6 band 20/22 group 1, got %f/%f group %d", band.Low, band.High, band.Group)
	}
}

func TestParseRule(t *testing.T) {
	rule, ok := parseRule(1, "a1z1.temp<=-700", "g=2&sw=on")
	if !ok {
		t.Fatal("expected rule to parse")
	}
	if rule.Area != 1 || rule.Zone != 1 {
		t.Errorf("expected area 1 zone 1, got area %d zone %d", rule.Area, rule.Zone)
	}
	if rule.Operator != "<=" {
		t.Errorf("expected operator <=, got %s", rule.Operator)
	}
	if rule.Temperature != -7 {
		t.Errorf("expected temperature -7, got %f", rule.Temperature)
	}
	if rule.Group != 2 {
		t.Errorf("expected group 2, got %d", rule.Group)
	}
	if !rule.SwitchOn {
		t.Errorf("expected switch on")
	}
}

func TestParseRuleInvalid(t *testing.T) {
	if _, ok := parseRule(5, "", ""); ok {
		t.Error("expected empty rule to fail parsing")
	}
	if _, ok := parseRule(5, "a1z1.temp<=-700", "garbage"); ok {
		t.Error("expected garbage exec to fail parsing")
	}
}

func TestPairThermostatBands(t *testing.T) {
	rules := []HaRule{
		{Area: 1, Zone: 1, Operator: "<=", Temperature: -7, Group: 2, SwitchOn: true},
		{Area: 1, Zone: 1, Operator: ">=", Temperature: -4, Group: 2, SwitchOn: false},
		{Area: 1, Zone: 6, Operator: "<=", Temperature: 20, Group: 1, SwitchOn: true},
		{Area: 1, Zone: 6, Operator: ">=", Temperature: 22, Group: 1, SwitchOn: false},
	}

	bands := PairThermostatBands(rules)
	if len(bands) != 2 {
		t.Fatalf("expected 2 bands, got %d", len(bands))
	}

	byZone := make(map[int]ThermostatBand)
	for _, b := range bands {
		byZone[b.Zone] = b
	}

	if band := byZone[1]; band.Low != -7 || band.High != -4 {
		t.Errorf("expected zone 1 band -7/-4, got %f/%f", band.Low, band.High)
	}
	if band := byZone[6]; band.Low != 20 || band.High != 22 {
		t.Errorf("expected zone 6 band 20/22, got %f/%f", band.Low, band.High)
	}
}

func TestPairThermostatBandsSkipsUnpaired(t *testing.T) {
	rules := []HaRule{
		{Area: 1, Zone: 3, Operator: "<=", Temperature: 10, Group: 1, SwitchOn: true},
	}

	bands := PairThermostatBands(rules)
	if len(bands) != 0 {
		t.Errorf("expected unpaired rule to be skipped, got %d bands", len(bands))
	}
}

func TestNewThermostatsSkipsWithoutSensor(t *testing.T) {
	rules := []HaRule{
		{Area: 1, Zone: 1, Operator: "<=", Temperature: -7, Group: 2, SwitchOn: true},
		{Area: 1, Zone: 1, Operator: ">=", Temperature: -4, Group: 2, SwitchOn: false},
	}

	thermostats := NewThermostats(rules, nil)
	if len(thermostats) != 0 {
		t.Errorf("expected no thermostats without a matching sensor, got %d", len(thermostats))
	}
}

func TestNewThermostatsDistinctIdsForSameZoneDifferentGroups(t *testing.T) {
	rules := []HaRule{
		{Area: 1, Zone: 6, Operator: "<=", Temperature: 20, Group: 1, SwitchOn: true},
		{Area: 1, Zone: 6, Operator: ">=", Temperature: 22, Group: 1, SwitchOn: false},
		{Area: 1, Zone: 6, Operator: "<=", Temperature: 18, Group: 3, SwitchOn: true},
		{Area: 1, Zone: 6, Operator: ">=", Temperature: 24, Group: 3, SwitchOn: false},
	}
	sensor := TemperatureSensor{
		Device:      Device{Id: "ZB:445001", Area: 1, Zone: 6, Name: "Kök", Cond: 1},
		Temperature: 21.5,
	}

	thermostats := NewThermostats(rules, []DeviceInterface{sensor})
	if len(thermostats) != 2 {
		t.Fatalf("expected 2 thermostats, got %d", len(thermostats))
	}
	if thermostats[0].Identify() == thermostats[1].Identify() {
		t.Errorf("expected distinct ids for different groups on the same zone, both got %q", thermostats[0].Identify())
	}
}

func TestNewThermostatsMatchesSensor(t *testing.T) {
	rules := []HaRule{
		{Area: 1, Zone: 6, Operator: "<=", Temperature: 20, Group: 1, SwitchOn: true},
		{Area: 1, Zone: 6, Operator: ">=", Temperature: 22, Group: 1, SwitchOn: false},
	}
	sensor := TemperatureSensor{
		Device:      Device{Id: "ZB:445001", Area: 1, Zone: 6, Name: "Kök", Cond: 1},
		Temperature: 21.5,
	}

	thermostats := NewThermostats(rules, []DeviceInterface{sensor})
	if len(thermostats) != 1 {
		t.Fatalf("expected 1 thermostat, got %d", len(thermostats))
	}
	if thermostats[0].Name != "Kök" {
		t.Errorf("expected name Kök, got %s", thermostats[0].Name)
	}
	if thermostats[0].CurrentTemp != 21.5 {
		t.Errorf("expected current temp 21.5, got %f", thermostats[0].CurrentTemp)
	}
}

func TestNewThermostatsOutOfOrderSensorHasNoCurrentTemp(t *testing.T) {
	rules := []HaRule{
		{Area: 1, Zone: 6, Operator: "<=", Temperature: 20, Group: 1, SwitchOn: true},
		{Area: 1, Zone: 6, Operator: ">=", Temperature: 22, Group: 1, SwitchOn: false},
	}
	sensor := TemperatureSensor{
		Device:      Device{Id: "ZB:445001", Area: 1, Zone: 6, Name: "Kök", Cond: 0, Status: ""},
		Temperature: 0,
	}

	thermostats := NewThermostats(rules, []DeviceInterface{sensor})
	if len(thermostats) != 1 {
		t.Fatalf("expected the thermostat to still be created for an out-of-order (not missing) sensor, got %d", len(thermostats))
	}
	if thermostats[0].HasCurrentTemp {
		t.Errorf("expected HasCurrentTemp false for an out-of-order sensor")
	}
	if thermostats[0].Name != "Kök" {
		t.Errorf("expected name Kök, got %s", thermostats[0].Name)
	}
}

func TestPairThermostatBandsSortedOutput(t *testing.T) {
	rules := []HaRule{
		{Area: 2, Zone: 1, Operator: "<=", Temperature: 10, Group: 1, SwitchOn: true},
		{Area: 2, Zone: 1, Operator: ">=", Temperature: 12, Group: 1, SwitchOn: false},
		{Area: 1, Zone: 6, Operator: "<=", Temperature: 20, Group: 1, SwitchOn: true},
		{Area: 1, Zone: 6, Operator: ">=", Temperature: 22, Group: 1, SwitchOn: false},
		{Area: 1, Zone: 6, Operator: "<=", Temperature: 18, Group: 3, SwitchOn: true},
		{Area: 1, Zone: 6, Operator: ">=", Temperature: 24, Group: 3, SwitchOn: false},
	}

	for i := 0; i < 20; i++ {
		bands := PairThermostatBands(rules)
		if len(bands) != 3 {
			t.Fatalf("expected 3 bands, got %d", len(bands))
		}
		if !(bands[0].Area == 1 && bands[0].Zone == 6 && bands[0].Group == 1) ||
			!(bands[1].Area == 1 && bands[1].Zone == 6 && bands[1].Group == 3) ||
			!(bands[2].Area == 2 && bands[2].Zone == 1 && bands[2].Group == 1) {
			t.Fatalf("expected stable area/zone/group-sorted output, got %+v", bands)
		}
	}
}

func TestPairThermostatBandsDuplicateRuleLastWins(t *testing.T) {
	rules := []HaRule{
		{Area: 1, Zone: 1, Operator: "<=", Temperature: -7, Group: 2, SwitchOn: true},
		{Area: 1, Zone: 1, Operator: "<=", Temperature: -9, Group: 2, SwitchOn: true},
		{Area: 1, Zone: 1, Operator: ">=", Temperature: -4, Group: 2, SwitchOn: false},
	}

	bands := PairThermostatBands(rules)
	if len(bands) != 1 {
		t.Fatalf("expected 1 band, got %d", len(bands))
	}
	if bands[0].Low != -9 {
		t.Errorf("expected the later duplicate <= rule to win (-9), got %f", bands[0].Low)
	}
}
