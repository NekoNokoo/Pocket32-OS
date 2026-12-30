package bridge

import "pocket32.local/pocket32/bridge/internal/language"

import "pocket32.local/pocket32/protocol"

func (s *Server) manageDevice(client credential, message protocol.Message) protocol.Message {
	id := message.RequestID
	if client.role != "studio" {
		return failure(id, "forbidden", language.T("Управление LAN-устройством доступно в Studio"))
	}
	var media protocol.DeviceMediaPermission
	var err error
	if message.Type == "device.media.set" {
		media, err = protocol.Decode[protocol.DeviceMediaPermission](message.Payload)
	} else {
		_, err = protocol.Decode[struct{}](message.Payload)
	}
	if err != nil || (message.Type == "device.media.set" && media.Enabled == nil) {
		return failure(id, "invalid_payload", language.T("Неверный формат запроса"))
	}
	device := s.lan.Load()
	if device == nil {
		if message.Type == "device.status" {
			return protocol.NewMessage("device.status", id, protocol.DeviceStatus{State: "disabled"})
		}
		return failure(id, "device_unavailable", language.T("LAN-вход Bridge выключен"))
	}
	if media.Enabled != nil {
		s.startupMu.Lock()
		defer s.startupMu.Unlock()
		pref, err := LoadDeviceLANPreference(s.store.path)
		if err != nil || device.managedListen == "" || device.managedListen != pref.Listen {
			return failure(id, "settings", language.T("Проверьте сохранённое подключение LAN и перезапустите Bridge."))
		}
		pref.Media = *media.Enabled
		if err := SaveDeviceLANPreference(s.store.path, pref); err != nil {
			return failure(id, "settings", language.T("Не удалось сохранить разрешения"))
		}
		device.mediaEnabled.Store(pref.Media)
		s.notify(catalogUpdated)
	}
	if message.Type == "device.pairing.renew" {
		code, err := device.newPairingCode()
		if err != nil {
			return failure(id, "pairing_failed", language.T("Не удалось выдать код сопряжения"))
		}
		return protocol.NewMessage("device.pairing.code", id, code)
	}
	if message.Type == "device.revoke" {
		if err := device.Revoke(); err != nil {
			return failure(id, "pairing_failed", language.T("Не удалось сохранить отзыв доступа"))
		}
	}
	status := device.auth.deviceStatus("wss://" + device.address + "/ws")
	if device.managedListen != "" {
		enabled := device.mediaEnabled.Load()
		status.MediaEnabled = &enabled
	}
	return protocol.NewMessage("device.status", id, status)
}
