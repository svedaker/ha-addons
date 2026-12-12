package climax

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
)

// Writing rules back (/action/haPost) is implemented in homeAutomationWrite.go.
//
// A rule edit in the panel's web UI (Settings > Home Automation, saved from
// /setting/ha.htm) POSTs application/x-www-form-urlencoded to
// /action/haPost — confirmed directly from that page's own JS
// ($.post("/action/haPost", $("#haform").serialize(), ...)) — with the full
// rule1..rule100/exec1..exec100 set re-sent every time (blank entries
// included), e.g.:
//
//	rule1=a1z1.temp<=-700&exec1=g=2&sw=on&rule2=a1z1.temp>=-400&exec2=g=2&sw=off&
//	rule3=a1z6.temp<=2000&exec3=g=1&sw=on&rule4=a1z6.temp>=2200&exec4=g=1&sw=off&
//	rule5=&exec5=&...rule100=&exec100=
//
// The response body on a successful save was confirmed as
// {"result": 1, "message": "Updated successfully."} — the same shape as the
// existing ApiResponse struct in climaxService.go, so a future
// SetHomeAutomationRules can decode into that directly, same as
// SetDeviceSwitch does.
//
// The page's own zone-name lookup (getZoneDevName/lookupDev, matching a
// rule's area+zone against /action/deviceListGet) confirms MatchTemperatureSensor
// below uses the same approach the panel itself does. The panel's rule
// grammar also supports a combined "temp between" form
// (a{area}z{zone}.temp>={low}&&a{area}z{zone}.temp<={high} as a single rule)
// and schedule prefixes (HHMM_/day==/WHHMM_/YYYYMMDD_ joined with &&) —
// ruleRegex below only matches the plain single-condition, no-schedule
// ("Always") form, which is what both real rules on this panel use.
//
// A sample real /action/haGet response is saved at
// testdata/haGet_response.json for reference, and a matching
// /action/deviceListGet response at testdata/deviceListGet_response.json —
// notably, the zone 6 ("Kök") temperature sensor is out of order in that
// sample (cond_ok=0, empty status, e.g. a low battery). That's a device
// fault, not a missing device, so NewThermostats still creates its
// thermostat — just with HasCurrentTemp false — rather than dropping it.

var ruleRegex = regexp.MustCompile(`^a(\d+)z(\d+)\.temp(<=|>=)(-?\d+)$`)
var execRegex = regexp.MustCompile(`^g=(\d+)&sw=(on|off)$`)

// HaRule is a single parsed rule/exec pair from /action/haGet, e.g.
// rule="a1z1.temp<=-700" + exec="g=2&sw=on".
type HaRule struct {
	Index       int
	Area        int
	Zone        int
	Operator    string  // "<=" or ">="
	Temperature float32 // degrees C, parsed from the panel's hundredths-of-a-degree encoding
	Group       int
	SwitchOn    bool
}

func parseRule(index int, rule string, exec string) (HaRule, bool) {
	ruleMatch := ruleRegex.FindStringSubmatch(rule)
	if ruleMatch == nil {
		return HaRule{}, false
	}
	execMatch := execRegex.FindStringSubmatch(exec)
	if execMatch == nil {
		return HaRule{}, false
	}

	area, _ := strconv.Atoi(ruleMatch[1])
	zone, _ := strconv.Atoi(ruleMatch[2])
	operator := ruleMatch[3]
	tempHundredths, _ := strconv.Atoi(ruleMatch[4])
	group, _ := strconv.Atoi(execMatch[1])
	switchOn := execMatch[2] == "on"

	return HaRule{
		Index:       index,
		Area:        area,
		Zone:        zone,
		Operator:    operator,
		Temperature: float32(tempHundredths) / 100,
		Group:       group,
		SwitchOn:    switchOn,
	}, true
}

// GetHomeAutomationRules fetches and parses the panel's configured Home
// Automation rules from /action/haGet. Empty rule slots are skipped.
func (cfg *ClimaxConfig) GetHomeAutomationRules() ([]HaRule, error) {
	body, err := cfg.fetchHaGetBody()
	if err != nil {
		return nil, err
	}
	return parseHaGetBody(body)
}

// fetchHaGetBody returns the raw /action/haGet response body.
func (cfg *ClimaxConfig) fetchHaGetBody() ([]byte, error) {
	urlStr := cfg.BaseUrl + "/action/haGet"

	req, err := http.NewRequest("GET", urlStr, nil)
	if err != nil {
		log.Printf("getHomeAutomationRules: could not create request: %s\n", err)
		return nil, err
	}
	cfg.AddHeaders(req)

	res, err := httpClient.Do(req)
	if err != nil {
		log.Printf("getHomeAutomationRules: error making http request: %s\n", err)
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		log.Printf("getHomeAutomationRules: unexpected status %d from %s\n", res.StatusCode, urlStr)
		return nil, fmt.Errorf("getHomeAutomationRules: unexpected status %d", res.StatusCode)
	}

	body, err := io.ReadAll(res.Body)
	if err != nil {
		log.Printf("getHomeAutomationRules: could not read response body: %s\n", err)
		return nil, err
	}

	return body, nil
}

// parseHaGetBody parses a raw /action/haGet response body (see
// testdata/haGet_response.json for a real example) into HaRules. Split out
// from GetHomeAutomationRules so it can be tested without an HTTP round trip.
//
// haform is decoded as map[string]interface{}, not map[string]string: a real
// response includes a non-string "dummy": 0 field alongside the rule/exec
// string fields.
func parseHaGetBody(body []byte) ([]HaRule, error) {
	var result struct {
		Forms struct {
			HaForm map[string]interface{} `json:"haform"`
		} `json:"forms"`
	}
	err := json.Unmarshal(body, &result)
	if err != nil {
		log.Printf("getHomeAutomationRules: could not unmarshal JSON: %s\n %s", err, string(body))
		return nil, err
	}

	var rules []HaRule
	for i := 1; i <= 100; i++ {
		rule, _ := result.Forms.HaForm[fmt.Sprintf("rule%d", i)].(string)
		exec, _ := result.Forms.HaForm[fmt.Sprintf("exec%d", i)].(string)
		if rule == "" || exec == "" {
			continue
		}
		if parsed, ok := parseRule(i, rule, exec); ok {
			rules = append(rules, parsed)
		} else {
			log.Printf("getHomeAutomationRules: could not parse rule %d: rule=%q exec=%q\n", i, rule, exec)
		}
	}

	return rules, nil
}

// ThermostatBand is a pair of hysteresis rules (one "<=" low threshold, one
// ">=" high threshold) for the same area/zone/group, e.g. "turn Group 2 on
// below -7.0°C, off above -4.0°C".
type ThermostatBand struct {
	Area  int
	Zone  int
	Group int
	Low   float32
	High  float32
}

// PairThermostatBands groups rules by area/zone/group into low/high bands.
// A zone/group with only one rule (no matching pair) is skipped, since a
// single threshold isn't a thermostat band.
func PairThermostatBands(rules []HaRule) []ThermostatBand {
	type key struct {
		area  int
		zone  int
		group int
	}
	bands := make(map[key]*ThermostatBand)
	hasLow := make(map[key]bool)
	hasHigh := make(map[key]bool)

	for _, r := range rules {
		k := key{r.Area, r.Zone, r.Group}
		band, exists := bands[k]
		if !exists {
			band = &ThermostatBand{Area: r.Area, Zone: r.Zone, Group: r.Group}
			bands[k] = band
		}
		switch r.Operator {
		case "<=":
			if hasLow[k] {
				log.Printf("PairThermostatBands: area %d zone %d group %d has more than one <= rule, %.2f overwritten by %.2f\n", r.Area, r.Zone, r.Group, band.Low, r.Temperature)
			}
			band.Low = r.Temperature
			hasLow[k] = true
		case ">=":
			if hasHigh[k] {
				log.Printf("PairThermostatBands: area %d zone %d group %d has more than one >= rule, %.2f overwritten by %.2f\n", r.Area, r.Zone, r.Group, band.High, r.Temperature)
			}
			band.High = r.Temperature
			hasHigh[k] = true
		}
	}

	var result []ThermostatBand
	for k, band := range bands {
		if hasLow[k] && hasHigh[k] {
			result = append(result, *band)
		}
	}
	// Map iteration order is randomized; sort so output (and MQTT discovery/
	// publish order) is stable from one poll to the next.
	sort.Slice(result, func(i, j int) bool {
		if result[i].Area != result[j].Area {
			return result[i].Area < result[j].Area
		}
		if result[i].Zone != result[j].Zone {
			return result[i].Zone < result[j].Zone
		}
		return result[i].Group < result[j].Group
	})
	return result
}

// Thermostat is a synthetic DeviceInterface for a ThermostatBand, combined
// with the current reading of whichever TemperatureSensor shares its
// area/zone (there is no temperature reading in the Home Automation rules
// themselves — only the on/off thresholds).
type Thermostat struct {
	Band           ThermostatBand
	Name           string
	CurrentTemp    float32
	HasCurrentTemp bool
}

// Identify includes Group, not just Area/Zone: two bands can share a zone's
// temperature sensor but control different groups (two separate rule pairs),
// and without Group they'd collide on the same ID, same MQTT topic, and
// overwrite each other's state every poll in whatever order Go's map
// iteration happens to produce that tick.
func (t Thermostat) Identify() string {
	return fmt.Sprintf("ha_thermostat_a%dz%dg%d", t.Band.Area, t.Band.Zone, t.Band.Group)
}

func (t Thermostat) DeviceType() DeviceType {
	return Home_Automation_Thermostat
}

func (t Thermostat) State() string {
	return fmt.Sprintf("%.2f|%.2f|%.2f|%t", t.Band.Low, t.Band.High, t.CurrentTemp, t.HasCurrentTemp)
}

// MatchTemperatureSensor finds the TemperatureSensor among devices sharing
// the given area/zone, so a Thermostat can borrow its name and current
// reading. ok is false only if no device at all exists for that area/zone
// (e.g. the zone was deleted on the panel) — a sensor that merely reports
// cond_ok=0 ("Out Of Order", e.g. a low battery) still exists and should
// keep its thermostat entity; NewThermostats decides whether its Temperature
// is trustworthy enough to publish as a current reading.
func MatchTemperatureSensor(devices []DeviceInterface, area int, zone int) (sensor TemperatureSensor, ok bool) {
	for _, d := range devices {
		if ts, isTempSensor := d.(TemperatureSensor); isTempSensor {
			if int(ts.Area) == area && int(ts.Zone) == zone {
				return ts, true
			}
		}
	}
	return TemperatureSensor{}, false
}

// NewThermostats pairs home automation rules with the current device list,
// producing one Thermostat per band that has a matching TemperatureSensor
// device. A band without any matching device at all is skipped (e.g. the
// zone was deleted on the panel) — but a matched sensor reporting cond_ok=0
// ("Out Of Order") still produces a thermostat, just with HasCurrentTemp
// false, since the device/zone still exists and the thresholds are still
// meaningful even without a trustworthy current reading.
func NewThermostats(rules []HaRule, devices []DeviceInterface) []Thermostat {
	var thermostats []Thermostat
	for _, band := range PairThermostatBands(rules) {
		sensor, ok := MatchTemperatureSensor(devices, band.Area, band.Zone)
		if !ok {
			log.Printf("NewThermostats: no temperature sensor found for area %d zone %d, skipping\n", band.Area, band.Zone)
			continue
		}
		hasCurrentTemp := sensor.IsOperational()
		if !hasCurrentTemp {
			log.Printf("NewThermostats: temperature sensor for area %d zone %d is out of order (cond_ok=%d), publishing without a current reading\n", band.Area, band.Zone, sensor.Cond)
		}
		thermostats = append(thermostats, Thermostat{
			Band:           band,
			Name:           sensor.Name,
			CurrentTemp:    sensor.Temperature,
			HasCurrentTemp: hasCurrentTemp,
		})
	}
	return thermostats
}
