package bridge

import (
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"pocket32.local/pocket32/bridge/internal/language"
	"sync/atomic"
	"time"

	"pocket32.local/pocket32/protocol"
)

// DeviceEndpoint exposes only the device role on a dedicated TLS listener.
type DeviceEndpoint struct {
	bridge           *Server
	address          string
	auth             *pairing
	slots            chan struct{}
	allowed          map[string]struct{}
	withMedia        map[string]struct{}
	mediaEnabled     atomic.Bool
	managedListen    string
	update           *DeviceUpdatePackage
	profileSwitching bool
}

type DeviceEndpointOptions struct {
	ManagedListen          string
	Media                  bool
	Actions                []string
	SkipUnavailableActions bool
	Update                 *DeviceUpdatePackage
	ProfileSwitching       bool
	CertificateFingerprint [sha256.Size]byte
}

func (s *Server) NewDeviceEndpoint(address string, actionIDs []string) (*DeviceEndpoint, string, error) {
	return s.NewDeviceEndpointWithOptions(address, DeviceEndpointOptions{Actions: actionIDs})
}

func (s *Server) NewDeviceEndpointWithOptions(address string, options DeviceEndpointOptions) (*DeviceEndpoint, string, error) {
	if s.lan.Load() != nil {
		return nil, "", errors.New("a LAN device endpoint is already configured")
	}
	policy := make(map[string]struct{}, len(options.Actions))
	catalog := make(map[string]string)
	for _, entry := range s.actionCatalog() {
		catalog[entry.ID] = entry.Kind
	}
	for _, id := range options.Actions {
		switch catalog[id] {
		case "application", "media", "diagnostic", "open":
			if actionIdentifier.MatchString(id) && s.host.Allows(id) {
				policy[id] = struct{}{}
				continue
			}
		}
		if options.SkipUnavailableActions {
			log.Printf("saved LAN action %q is no longer available", id)
			continue
		}
		return nil, "", fmt.Errorf("action %q is not available for LAN use", id)
	}
	auth := emptyPairing()
	if options.CertificateFingerprint != ([sha256.Size]byte{}) {
		scope := fmt.Sprintf("%s:%x", s.host.Mode(), options.CertificateFingerprint)
		var err error
		auth, err = restoreDevicePairing(s.store.path+".lan-pairing.json", scope)
		if err != nil {
			return nil, "", fmt.Errorf("open LAN pairing store: %w", err)
		}
	}
	device := &DeviceEndpoint{
		bridge: s, address: address, auth: auth, slots: make(chan struct{}, 4), allowed: policy, update: options.Update, profileSwitching: options.ProfileSwitching,
	}
	if player, ok := s.host.(mediaHost); ok {
		device.managedListen = options.ManagedListen
		device.withMedia = maps.Clone(policy)
		for _, entry := range player.mediaActions() {
			device.withMedia[entry.ID] = struct{}{}
		}
		device.mediaEnabled.Store(options.Media)
	}
	code, err := device.RenewCode()
	if err != nil {
		_ = auth.close()
		return nil, "", err
	}
	if !s.lan.CompareAndSwap(nil, device) {
		_ = auth.close()
		return nil, "", errors.New("a LAN device endpoint is already configured")
	}
	return device, code, nil
}

func (d *DeviceEndpoint) RenewCode() (string, error) {
	result, err := d.newPairingCode()
	return result.Code, err
}

func (d *DeviceEndpoint) newPairingCode() (protocol.DevicePairingCode, error) {
	code, err := randomHex(6)
	if err != nil {
		return protocol.DevicePairingCode{}, err
	}
	revision, expires := d.auth.resetCodes(map[string][sha256.Size]byte{"device": sha256.Sum256([]byte(code))})
	if revision == 0 {
		return protocol.DevicePairingCode{}, errors.New("LAN pairing is closed")
	}
	return protocol.DevicePairingCode{Code: code, Revision: revision, ExpiresAt: expires.UTC().Format(time.RFC3339Nano)}, nil
}

// Revoke cancels pairing and invalidates already-issued device credentials.
func (d *DeviceEndpoint) Revoke() error {
	d.bridge.actionMu.Lock()
	defer d.bridge.actionMu.Unlock()
	return d.auth.revokeAll()
}

// Close disconnects clients and releases the store while keeping its saved pairing.
func (d *DeviceEndpoint) Close() error {
	d.bridge.actionMu.Lock()
	defer d.bridge.actionMu.Unlock()
	err := d.auth.close()
	d.bridge.lan.CompareAndSwap(d, nil)
	return err
}

func (d *DeviceEndpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil || r.TLS.Version < tls.VersionTLS12 || r.Host != d.address || len(r.Header.Values("Origin")) != 0 {
		http.Error(w, "device endpoint requires TLS and a native client", http.StatusForbidden)
		return
	}
	if r.URL.EscapedPath() != "/ws" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		http.NotFound(w, r)
		return
	}
	d.bridge.acceptSocket(w, r, d.auth, d.slots, d.handle, d.auth.track, d.launchersMessage, d.profileSwitching)
}

func (d *DeviceEndpoint) handle(client credential, message protocol.Message) (protocol.Message, *recordedAction) {
	switch message.Type {
	case "heartbeat":
		return d.bridge.handle(client, message)
	case "device.profile.activate":
		return d.activateProfile(client, message), nil
	case "update.offer", "update.chunk":
		return d.updateMessage(message), nil
	case "action.execute":
		body, err := protocol.Decode[protocol.DeviceActionRequest](message.Payload)
		if err != nil || !actionIdentifier.MatchString(body.ID) {
			return failure(message.RequestID, "invalid_payload", language.T("Укажите идентификатор действия")), nil
		}
		if (client.persistent || body.ActionEpoch != "") && body.ActionEpoch != d.auth.actionEpoch {
			return failure(message.RequestID, "action_epoch", language.T("Bridge был перезапущен. Нажмите действие снова.")), nil
		}
		return d.bridge.startAction(message, body.ID, 0, client.revoked, d.policy())
	default:
		return failure(message.RequestID, "forbidden", language.T("Сообщение недоступно сетевому устройству")), nil
	}
}

// Both maps are immutable. Explicitly allowed single actions remain independent
// of the blanket grant for built-in media controls.
func (d *DeviceEndpoint) policy() map[string]struct{} {
	if d.mediaEnabled.Load() {
		return d.withMedia
	}
	return d.allowed
}
