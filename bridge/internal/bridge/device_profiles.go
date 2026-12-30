package bridge

import "pocket32.local/pocket32/bridge/internal/language"

import "pocket32.local/pocket32/protocol"

func (d *DeviceEndpoint) activateProfile(client credential, message protocol.Message) protocol.Message {
	if !d.profileSwitching || client.role != "device" {
		return failure(message.RequestID, "forbidden", language.T("Выбор профиля отключён на LAN-входе"))
	}
	req, err := protocol.Decode[protocol.DeviceProfileActivation](message.Payload)
	if err != nil || !actionIdentifier.MatchString(req.ID) || !validRevision(req.Revision) {
		return failure(message.RequestID, "invalid_payload", language.T("Укажите профиль и текущую ревизию"))
	}
	s := d.bridge
	s.actionMu.Lock()
	defer s.actionMu.Unlock()
	select {
	case <-client.revoked:
		return failure(message.RequestID, "auth_failed", language.T("Сессия устройства отозвана"))
	default:
	}
	saved, err := s.store.ActivateProfile(req.Revision, req.ID)
	if err != nil {
		return profileFailure(message.RequestID, err)
	}
	s.notify(profileUpdated)
	return protocol.NewMessage("device.profile.activated", message.RequestID, protocol.DeviceProfileActivation{
		ID: saved.Profile.ID, Revision: saved.Revision,
	})
}
