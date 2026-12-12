package climax

// DeviceRepository remembers which devices have been announced to Home
// Assistant (discovered) and the last state published for each.
//
// The two are tracked separately on purpose: HA subscribes to a device's
// state topic only after it has processed the discovery message, so a state
// message sent in the same poll as discovery is lost (state is not
// retained). Discovery therefore happens in one poll and the first state is
// published in the next.
type DeviceRepository struct {
	devices    map[string]DeviceInterface
	discovered map[string]DeviceType
}

func NewMemoryDeviceRepository() DeviceRepository {
	return DeviceRepository{
		devices:    make(map[string]DeviceInterface),
		discovered: make(map[string]DeviceType),
	}
}

// IsNewDevice reports whether discovery has not yet been published for the id.
func (d *DeviceRepository) IsNewDevice(deviceID string) bool {
	_, discovered := d.discovered[deviceID]
	return !discovered
}

// MarkDiscovered records that discovery has been published for the device.
func (d *DeviceRepository) MarkDiscovered(device DeviceInterface) {
	d.discovered[device.Identify()] = device.DeviceType()
}

func (d DeviceRepository) GetDevice(id string) (DeviceInterface, bool) {
	lastValue, exist := d.devices[id]
	return lastValue, exist
}

// AddOrUpdate stores the device and reports whether its state is new or
// changed since the last call, i.e. whether a state message should be sent.
func (d DeviceRepository) AddOrUpdate(device DeviceInterface) bool {
	deviceId := device.Identify()
	lastValue, exist := d.devices[deviceId]

	if !exist || lastValue.State() != device.State() {
		d.devices[deviceId] = device
		return true
	}
	return false
}

// Remove forgets the device entirely, so it is rediscovered if it comes back.
func (d *DeviceRepository) Remove(deviceID string) {
	delete(d.devices, deviceID)
	delete(d.discovered, deviceID)
}

// IdsOfType returns the ids of all discovered devices of the given type, e.g.
// to detect which previously announced devices have disappeared from the
// panel's current list/rule set and should be unregistered. It includes
// devices whose first state has not been published yet.
func (d DeviceRepository) IdsOfType(t DeviceType) []string {
	var ids []string
	for id, deviceType := range d.discovered {
		if deviceType == t {
			ids = append(ids, id)
		}
	}
	return ids
}
