package protocol

type Hello struct {
	Mode        string `json:"mode"`
	ActionEpoch string `json:"actionEpoch,omitempty"`
}

type PairRequest struct {
	Role        string `json:"role"`
	Code        string `json:"code"`
	ActionEpoch string `json:"actionEpoch,omitempty"`
}

type DeviceActionRequest struct {
	ID          string `json:"id"`
	ActionEpoch string `json:"actionEpoch,omitempty"`
}

// DeviceStatus describes the single LAN device identity managed by local Studio.
type DeviceStatus struct {
	MediaEnabled  *bool  `json:"mediaEnabled,omitempty"`
	State         string `json:"state"`
	Address       string `json:"address,omitempty"`
	CodeAvailable bool   `json:"codeAvailable"`
	CodeRevision  uint64 `json:"codeRevision"`
}

type DevicePairingCode struct {
	Code      string `json:"code"`
	Revision  uint64 `json:"revision"`
	ExpiresAt string `json:"expiresAt"`
}

type DeviceMediaPermission struct {
	Enabled *bool `json:"enabled"`
}
