package main

import (
	"climax/climax"
	"climax/mqttService"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type Config struct {
	Mqtt   mqttService.MqttConfig `json:"mqtt"`
	Climax climax.ClimaxConfig    `json:"climax"`
}

func main() {
	var cfg Config
	optionsPath := "data/options.json"

	file, err := os.Open(optionsPath)
	if err != nil {
		fmt.Println("Error opening file:", err)
		return
	}
	defer file.Close()

	err = json.NewDecoder(file).Decode(&cfg.Mqtt)
	if err != nil {
		fmt.Println("Error decoding JSON:", err)
		return
	}

	file.Seek(0, 0)
	err = json.NewDecoder(file).Decode(&cfg.Climax)
	if err != nil {
		fmt.Println("Error decoding JSON:", err)
		return
	}

	log.Printf("MQTT Config: %v\n", cfg.Mqtt)
	log.Printf("Climax Config: %v\n", cfg.Climax)

	server(&cfg)
}

func server(config *Config) {
	const pollInterval = 10 * time.Second
	const heartbeatExpireSec = 90

	mqttClient := mqttService.Connect(config.Mqtt)
	repo := climax.NewMemoryDeviceRepository()

	messageHandler := func(client mqtt.Client, msg mqtt.Message) {
		handleMessage(config, client, msg)
	}

	mqttService.Subscribe(mqttClient, "climax2mqtt/switches/#", messageHandler)
	mqttService.PublishHeartbeat(mqttClient, heartbeatExpireSec)

	// Periodically fetch devices and publish updates
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	for {
		select {
		case <-ticker.C:
			mqttService.PublishHeartbeat(mqttClient, heartbeatExpireSec)
			if err := pollOnce(config, &repo, mqttClient); err != nil {
				log.Printf("Error fetching devices: %v", err)
				logMemoryUsage("after poll error")
				continue
			}
			logMemoryUsage("after poll")
		case sig := <-sigCh:
			log.Printf("Received signal %v, shutting down", sig)
			mqttService.PublishOfflineStatus(mqttClient)
			return
		}
	}
}

// pollOnce fetches the device list and the Home Automation rules from the
// panel and publishes discovery/state for anything new or changed. Only a
// failed device fetch is returned as an error; a failed rules fetch is logged
// and leaves the thermostats as they were until the next poll.
func pollOnce(config *Config, repo *climax.DeviceRepository, mqttClient mqtt.Client) error {
	devices, err := config.Climax.GetDevices()
	if err != nil {
		return err
	}
	// The panel answered: this, not the poll tick, is what "last panel
	// response" in HA means. A failed fetch above publishes nothing, so the
	// sensor goes stale and expire_after marks it unknown.
	mqttService.PublishLastPanelResponse(mqttClient, time.Now())

	for _, device := range devices {
		publishIfNewOrChanged(device, repo, mqttClient)
	}

	rules, err := config.Climax.GetHomeAutomationRules()
	if err != nil {
		log.Printf("Error fetching home automation rules: %v", err)
		return nil
	}
	thermostats := climax.NewThermostats(rules, devices)
	currentThermostatIds := make(map[string]bool, len(thermostats))
	for _, thermostat := range thermostats {
		currentThermostatIds[thermostat.Identify()] = true
		publishIfNewOrChanged(thermostat, repo, mqttClient)
	}
	// A thermostat whose rules disappeared from the panel (band removed or
	// its zone deleted) is no longer in thermostats this poll. Clear its
	// retained discovery message so it doesn't linger in HA forever with
	// stale target temperatures.
	for _, deviceId := range repo.IdsOfType(climax.Home_Automation_Thermostat) {
		if currentThermostatIds[deviceId] {
			continue
		}
		log.Printf("Thermostat %s no longer present, unregistering\n", deviceId)
		unregister := climax.MqttUnregisterMessage("climate", deviceId)
		mqttService.Publish(mqttClient, unregister.Topic, unregister.Message, unregister.Retain)
		repo.Remove(deviceId)
	}
	return nil
}

func publishIfNewOrChanged(device climax.DeviceInterface, repo *climax.DeviceRepository, mqttClient mqtt.Client) {
	if repo.IsNewDevice(device.Identify()) {
		// Discovery only in this poll: HA subscribes to the state topic
		// after handling discovery, so a state sent now would be lost.
		// The device isn't stored yet, so AddOrUpdate sends its first
		// state on the next poll (~10 s later).
		publishDiscoveryMessages(device, mqttClient)
		repo.MarkDiscovered(device)
		return
	}
	if repo.AddOrUpdate(device) {
		publishUpdateValueMessage(device, mqttClient)
	}
}

func handleMessage(config *Config, client mqtt.Client, msg mqtt.Message) {
	topic := msg.Topic()
	payload := string(msg.Payload())

	log.Printf("Received message on topic %s: %s\n", topic, payload)

	parts := strings.Split(topic, "/")
	if len(parts) < 4 {
		log.Printf("Invalid topic format: %s\n", topic)
		return
	}
	deviceID := parts[2]
	formattedDeviceID := insertColonAfterZB(deviceID)

	var switchState bool
	switch payload {
	case "ON":
		switchState = true
	case "OFF":
		switchState = false
	default:
		log.Printf("Received unknown switch state: %s\n", payload)
		return
	}

	if err := config.Climax.SetDeviceSwitch(formattedDeviceID, switchState); err != nil {
		log.Printf("Error setting device switch on %s to %s: %s\n", formattedDeviceID, payload, err)
	}
}

func insertColonAfterZB(deviceId string) string {
	if strings.HasPrefix(deviceId, "ZB") && len(deviceId) > 2 {
		return deviceId[:2] + ":" + deviceId[2:]
	}
	return deviceId
}

func publishDiscoveryMessages(device climax.DeviceInterface, mqttClient mqtt.Client) {
	switch dev := device.(type) {
	case climax.TemperatureSensor:
		publishIfNoError(dev.MqttDiscoveryMessageTemperature(), device, mqttClient)
	case climax.PowerSwitchMeter:
		publishIfNoError(dev.MqttDiscoveryMessageEnergy(), device, mqttClient)
		publishIfNoError(dev.MqttDiscoveryMessageSwitch(), device, mqttClient)
		publishIfNoError(dev.MqttDiscoveryMessagePower(), device, mqttClient)
	case climax.Thermostat:
		publishIfNoError(dev.MqttDiscoveryMessageClimate(), device, mqttClient)
	default:
		log.Printf("Unsupported device type for device Id %s %s", dev.Identify(), dev)
	}
}

func publishUpdateValueMessage(device climax.DeviceInterface, mqttClient mqtt.Client) {
	switch dev := device.(type) {
	case climax.TemperatureSensor:
		publishIfNoError(dev.MqttUpdateValueMessage(), device, mqttClient)
	case climax.PowerSwitchMeter:
		publishIfNoError(dev.MqttUpdateValueMessage(), device, mqttClient)
	case climax.Thermostat:
		publishIfNoError(dev.MqttUpdateValueMessage(), device, mqttClient)
	default:
		log.Printf("Unsupported device type for device ID %s", dev.Identify())

	}
}

func publishIfNoError(mqttMessage climax.MqttMessage, device climax.DeviceInterface, mqttClient mqtt.Client) {
	if mqttMessage.Err != nil {
		log.Printf("Error generating discovery message for device %s: %v", device.Identify(), mqttMessage.Err)
		return
	}
	log.Printf("Publis to topic %s with message %s", mqttMessage.Topic, string(mqttMessage.Message))
	mqttService.Publish(mqttClient, mqttMessage.Topic, mqttMessage.Message, mqttMessage.Retain)
}
