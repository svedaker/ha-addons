package climax

type DeviceRepository struct {
	devices map[string]DeviceInterface
}

func NewMemoryDeviceRepository() DeviceRepository {
	return DeviceRepository{
		devices: make(map[string]DeviceInterface),
	}
}

func (d *DeviceRepository) IsNewDevice(deviceID string) bool {
	_, exists := d.devices[deviceID]
	return !exists
}

func (d DeviceRepository) GetDevice(id string) (DeviceInterface, bool) {
	lastValue, exist := d.devices[id]
	return lastValue, exist
}

func (d DeviceRepository) AddOrUpdate(device DeviceInterface) bool {
	deviceId := device.Identify()
	lastValue, exist := d.devices[deviceId]

	if !exist || lastValue.State() != device.State() {
		d.devices[deviceId] = device
		return true
	}
	return false
}

func (d *DeviceRepository) Remove(deviceID string) {
	delete(d.devices, deviceID)
}

// IdsOfType returns the ids of all stored devices of the given type, e.g. to
// detect which previously-seen devices have disappeared from the panel's
// current list/rule set and should be unregistered.
func (d DeviceRepository) IdsOfType(t DeviceType) []string {
	var ids []string
	for id, dev := range d.devices {
		if dev.DeviceType() == t {
			ids = append(ids, id)
		}
	}
	return ids
}
