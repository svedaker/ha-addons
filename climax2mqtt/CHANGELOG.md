
- 0.4.1 Fix: no Online state for device types without HA entities (smoke detector, Hue sensor)

- 0.4.0 Online sensor per device
  - New: a diagnostic "Online" connectivity sensor per temperature sensor and power switch; it changes only when the device goes out of or back in order, so its last changed time in HA is when the device last stopped or resumed reporting
  - The Online state is retained (correct right after an HA restart) and follows the add-on status, so it shows unavailable while the add-on is stopped
  - Fix: devices without a name are logged as "unnamed" instead of a blank name

- 0.3.1 Quieter log, shorter names, retries
  - Change: a device going out of order or coming back is logged once, with its last value and when that value last changed, instead of every 10 s
  - Fix: entity names no longer repeat the device name ("Kök 3 Power Switch", not "Kök 3 Kök 3 Power Switch")
  - New: thermostat and switch writes are retried up to 3 times (5 s, 10 s apart) on timeouts and lost answers; invalid values are reported, not retried

- 0.3.0 Change thermostat thresholds from Home Assistant
  - New: setting the low/high temperature on a thermostat in HA rewrites that Home Automation rule on the panel (/action/haPost)
  - Safety: only the edited rule changes; the write is refused if the rule set is incomplete, the band is not exactly one low + one high rule, low would not be below high, or the value is outside -30..40 °C; the result is read back and verified

- 0.2.2 Thermostats use mode "heat" instead of "heat_cool": the panel rules only switch heating on and off

- 0.2.1 Fix entities staying unknown after discovery
  - Fix: first state is sent on the poll after discovery (~10 s later); sent together with discovery it arrived before HA subscribed and was lost
  - Fix: thermostats are named after the device only ("Kök", not "Kök Kök") and accept -30..40 °C so outdoor bands like -7/-4 °C are not clamped

- 0.2.0 Thermostats from Home Automation rules, security fixes and dependency updates
  - New: Home Assistant climate entity per Home Automation temperature rule pair (low/high band + current temperature from the zone sensor)
  - Security: panel login now uses climax_username/climax_password from the add-on options (was hardcoded)
  - Security: passwords are no longer written to the add-on log
  - Fix: 10 s timeout on panel requests so a hung panel no longer stops all updates
  - Fix: out-of-order devices publish null (unknown in HA) instead of 0, so energy totals no longer reset
  - Change: "Last Update" sensor renamed "Last Panel Response" and only updated when the Climax panel answers (goes unknown after 90 s without an answer); "Status" still shows whether the add-on is running
  - Build: Go 1.26, paho.mqtt.golang v1.5.2, golang.org/x/net v0.65.0, golang.org/x/sync v0.25.0; Go image pinned in Dockerfile (build.yaml removed, deprecated by the Supervisor)

- 0.1.15 Reduce runtime memory log spam by throttling periodic snapshots and lower default GOMEMLIMIT to 32 MiB
- 0.1.14 Add MQTT heartbeat and status (LWT) with Home Assistant discovery for last update timestamp and online/offline state
- 0.1.13 Added stage_class to mqtt discovery message
- 0.1.12 Update dependencies for security vulnerabilities, added retaing flag on config messages (golang.org/x/net v0.50.0, paho.mqtt.golang v1.5.1)
- 0.1.11 Fix none negative values for power 
- 0.1.10 Handle set ON, OFF
- fix climax url
- fix config user -> username
- read json options.
- print content
- list files in data
- read /data/options.json
- print env
- fix mqtt_server
- up version
- fix env name
- Move in to directory
- add build.yaml
- add addon files
- sensor -> switch
- add env settings
- Fix update value
- Fix id
- New version
- Initial commit