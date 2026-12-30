package bridge

import "pocket32.local/pocket32/protocol"

func (d *DeviceEndpoint) launchersMessage(record Record) protocol.Message {
	bridge := d.bridge
	policy := d.policy()
	items := make([]protocol.DeviceLauncher, 0)
	for _, entry := range bridge.actionCatalog() {
		if _, allowed := policy[entry.ID]; !allowed || !bridge.host.Allows(entry.ID) || !record.Profile.HasAction(entry.ID) {
			continue
		}
		kind := entry.Kind
		if kind == "open" {
			kind = "application"
		}
		items = append(items, protocol.DeviceLauncher{ID: entry.ID, Label: entry.Label, Kind: kind})
	}
	for _, app := range bridge.approvedApps() {
		if record.Profile.HasAction(app.ID) {
			items = append(items, protocol.DeviceLauncher{ID: app.ID, Label: app.Label, Kind: "application"})
		}
	}
	if _, ok := bridge.host.(shortcutHost); ok {
		for _, entry := range bridge.shortcuts.snapshot().Shortcuts {
			if entry.Device && !bridge.host.Allows(entry.ID) && record.Profile.HasAction(entry.ID) {
				items = append(items, protocol.DeviceLauncher{ID: entry.ID, Label: entry.Label, Kind: "shortcut"})
			}
		}
	}
	return protocol.NewMessage("device.launchers", "", protocol.DeviceLaunchers{
		Revision: record.Revision, Items: items[:min(len(items), protocol.MaxDeviceLaunchers)],
	})
}
