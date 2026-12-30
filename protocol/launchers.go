package protocol

const MaxDeviceLaunchers = 96

type DeviceLauncher struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

type DeviceLaunchers struct {
	Revision uint64           `json:"revision"`
	Items    []DeviceLauncher `json:"items"`
}
