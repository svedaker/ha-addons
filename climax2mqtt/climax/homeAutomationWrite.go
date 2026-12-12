package climax

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// The panel stores all Home Automation rules as one form (rule1..rule100 +
// exec1..exec100) and its own web UI saves them by POSTing the whole form to
// /action/haPost. A write here does the same: read the current form, change
// only the one rule being edited, send all 200 fields back, then read the form
// again to confirm the change stuck.
//
// The panel is the source of truth for the alarm system's automation, so every
// step that could lose or mangle other rules refuses to write instead.

const (
	haRuleSlots = 100

	// Thresholds HA may set. Matches min_temp/max_temp in the climate
	// discovery message.
	ThermostatMinTemp = -30.0
	ThermostatMaxTemp = 40.0
)

const (
	LowThreshold  = "<="
	HighThreshold = ">="
)

// ErrThresholdRejected marks a threshold change that was refused before
// anything was sent to the panel (invalid value, unsafe rule set). Retrying
// would give the same answer, so callers report it instead.
var ErrThresholdRejected = errors.New("threshold change rejected")

// haWriteMu serializes rule writes: two writes interleaving their
// read-modify-write would make the second one undo the first.
var haWriteMu sync.Mutex

// haForm is the complete set of rule/exec fields as the panel stores them.
type haForm map[string]string

// parseHaForm extracts all rule1..100/exec1..100 fields from an /action/haGet
// body. Unlike parseHaGetBody it requires every field to be present (empty is
// fine): a partial form must never be written back, or the missing rules would
// be erased on the panel.
func parseHaForm(body []byte) (haForm, error) {
	var result struct {
		Forms struct {
			HaForm map[string]interface{} `json:"haform"`
		} `json:"forms"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("haGet: could not unmarshal JSON: %w", err)
	}

	form := make(haForm, 2*haRuleSlots)
	for i := 1; i <= haRuleSlots; i++ {
		for _, prefix := range []string{"rule", "exec"} {
			key := fmt.Sprintf("%s%d", prefix, i)
			raw, present := result.Forms.HaForm[key]
			if !present {
				return nil, fmt.Errorf("%w: haGet field %s missing, refusing to write an incomplete rule set", ErrThresholdRejected, key)
			}
			value, isString := raw.(string)
			if !isString {
				return nil, fmt.Errorf("%w: haGet field %s is %T, not a string", ErrThresholdRejected, key, raw)
			}
			form[key] = value
		}
	}
	return form, nil
}

func (form haForm) values() url.Values {
	values := make(url.Values, len(form))
	for key, value := range form {
		values.Set(key, value)
	}
	return values
}

// formatRule builds a plain "always" temperature rule in the panel's grammar,
// with the temperature in hundredths of a degree (e.g. -6.0 °C -> -600).
func formatRule(area, zone int, operator string, celsius float64) string {
	return fmt.Sprintf("a%dz%d.temp%s%d", area, zone, operator, int(math.Round(celsius*100)))
}

// findBandRules returns the form index of the low and high rule for the
// area/zone/group band. Each must exist exactly once.
func findBandRules(form haForm, area, zone, group int) (lowIndex, highIndex int, low, high HaRule, err error) {
	matches := map[string][]HaRule{}
	for i := 1; i <= haRuleSlots; i++ {
		rule, ok := parseRule(i, form[fmt.Sprintf("rule%d", i)], form[fmt.Sprintf("exec%d", i)])
		if !ok || rule.Area != area || rule.Zone != zone || rule.Group != group {
			continue
		}
		matches[rule.Operator] = append(matches[rule.Operator], rule)
	}
	for _, operator := range []string{LowThreshold, HighThreshold} {
		if count := len(matches[operator]); count != 1 {
			return 0, 0, HaRule{}, HaRule{}, fmt.Errorf("%w: expected exactly one %s rule for area %d zone %d group %d, found %d", ErrThresholdRejected, operator, area, zone, group, count)
		}
	}
	low, high = matches[LowThreshold][0], matches[HighThreshold][0]
	return low.Index, high.Index, low, high, nil
}

// SetThermostatThreshold changes the low ("<=", heating on) or high (">=",
// heating off) temperature of the rule pair controlling the given
// area/zone/group, keeping every other rule on the panel unchanged.
func (cfg *ClimaxConfig) SetThermostatThreshold(area, zone, group int, operator string, celsius float64) error {
	if operator != LowThreshold && operator != HighThreshold {
		return fmt.Errorf("%w: unknown threshold operator %q", ErrThresholdRejected, operator)
	}
	if math.IsNaN(celsius) || celsius < ThermostatMinTemp || celsius > ThermostatMaxTemp {
		return fmt.Errorf("%w: temperature %.2f °C is outside %.0f..%.0f °C", ErrThresholdRejected, celsius, ThermostatMinTemp, ThermostatMaxTemp)
	}

	haWriteMu.Lock()
	defer haWriteMu.Unlock()

	body, err := cfg.fetchHaGetBody()
	if err != nil {
		return err
	}
	form, err := parseHaForm(body)
	if err != nil {
		return err
	}
	lowIndex, highIndex, low, high, err := findBandRules(form, area, zone, group)
	if err != nil {
		return err
	}

	// The low threshold must stay below the high one, or the panel would
	// switch the heater on and off on the same reading.
	newLow, newHigh := float64(low.Temperature), float64(high.Temperature)
	index := lowIndex
	if operator == LowThreshold {
		newLow = celsius
	} else {
		newHigh = celsius
		index = highIndex
	}
	if newLow >= newHigh {
		return fmt.Errorf("%w: low threshold %.2f °C must be below high threshold %.2f °C", ErrThresholdRejected, newLow, newHigh)
	}

	ruleKey := fmt.Sprintf("rule%d", index)
	newRule := formatRule(area, zone, operator, celsius)
	if form[ruleKey] == newRule {
		log.Printf("SetThermostatThreshold: %s already %q, nothing to write\n", ruleKey, newRule)
		return nil
	}
	log.Printf("SetThermostatThreshold: %s %q -> %q\n", ruleKey, form[ruleKey], newRule)
	form[ruleKey] = newRule

	if err := cfg.postHaForm(form); err != nil {
		return err
	}

	// Read back: the panel answers result=1 even for things it silently
	// ignores, so only the stored form proves the write.
	body, err = cfg.fetchHaGetBody()
	if err != nil {
		return fmt.Errorf("written, but could not read back to verify: %w", err)
	}
	stored, err := parseHaForm(body)
	if err != nil {
		return fmt.Errorf("written, but could not read back to verify: %w", err)
	}
	if stored[ruleKey] != newRule {
		return fmt.Errorf("panel stored %s=%q, expected %q", ruleKey, stored[ruleKey], newRule)
	}
	return nil
}

func (cfg *ClimaxConfig) postHaForm(form haForm) error {
	urlStr := cfg.BaseUrl + "/action/haPost"
	req, err := http.NewRequest("POST", urlStr, strings.NewReader(form.values().Encode()))
	if err != nil {
		return err
	}
	cfg.AddHeaders(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")

	res, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("haPost: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("haPost: unexpected status %d", res.StatusCode)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("haPost: could not read response: %w", err)
	}
	var apiResp ApiResponse
	if err := json.Unmarshal(body, &apiResp); err != nil {
		return fmt.Errorf("haPost: could not unmarshal response %q: %w", string(body), err)
	}
	if apiResp.Result != 1 {
		return errors.New("haPost: failed with message: " + apiResp.Message)
	}
	return nil
}

// ParseThermostatId reverses Thermostat.Identify ("ha_thermostat_a1z1g2").
func ParseThermostatId(id string) (area, zone, group int, err error) {
	// Sscanf ignores trailing text, so the round trip through Identify is
	// what rejects ids like "ha_thermostat_a1z1g2x".
	if _, err := fmt.Sscanf(id, "ha_thermostat_a%dz%dg%d", &area, &zone, &group); err != nil {
		return 0, 0, 0, fmt.Errorf("not a thermostat id: %q", id)
	}
	if (Thermostat{Band: ThermostatBand{Area: area, Zone: zone, Group: group}}).Identify() != id {
		return 0, 0, 0, fmt.Errorf("not a thermostat id: %q", id)
	}
	return area, zone, group, nil
}
