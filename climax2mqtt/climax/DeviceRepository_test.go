package climax

import "testing"

func TestDeviceRepository_DiscoveryThenState(t *testing.T) {
	repo := NewMemoryDeviceRepository()
	thermostat := Thermostat{Band: ThermostatBand{Area: 1, Zone: 1, Group: 2, Low: -7, High: -4}}
	id := thermostat.Identify()

	if !repo.IsNewDevice(id) {
		t.Fatal("expected an unseen device to be new")
	}
	repo.MarkDiscovered(thermostat)
	if repo.IsNewDevice(id) {
		t.Error("expected a discovered device to no longer be new")
	}
	if ids := repo.IdsOfType(Home_Automation_Thermostat); len(ids) != 1 || ids[0] != id {
		t.Errorf("expected discovered-but-not-stored thermostat in IdsOfType, got %v", ids)
	}
	if !repo.AddOrUpdate(thermostat) {
		t.Error("expected the first AddOrUpdate after discovery to report a state to send")
	}
	if repo.AddOrUpdate(thermostat) {
		t.Error("expected an unchanged state not to be sent again")
	}

	repo.Remove(id)
	if !repo.IsNewDevice(id) {
		t.Error("expected a removed device to be rediscovered if it comes back")
	}
	if ids := repo.IdsOfType(Home_Automation_Thermostat); len(ids) != 0 {
		t.Errorf("expected no thermostats after Remove, got %v", ids)
	}
}
