package protocol

import (
	"encoding/hex"
	"errors"
	"net/netip"
	"strings"
)

const MaxDeviceSDSetupBytes = 8192

type DeviceSDSetup struct {
	Version int    `json:"v"`
	Host    string `json:"host"`
	Port    uint16 `json:"port"`
	CA      string `json:"ca"`
	Pin     string `json:"pin"`
}

func ParseDeviceSDSetup(data []byte) (DeviceSDSetup, error) {
	setup, err := DecodeDocument[DeviceSDSetup](data, MaxDeviceSDSetupBytes)
	if err != nil {
		return DeviceSDSetup{}, err
	}
	address, err := netip.ParseAddr(setup.Host)
	if err != nil || !address.Is4() || address.As4()[0] == 0 || address.As4()[0] >= 224 ||
		setup.Version != 1 || setup.Port == 0 || len(setup.CA) >= 4096 || strings.ContainsRune(setup.CA, '\x00') ||
		!strings.Contains(setup.CA, "-----BEGIN CERTIFICATE-----") || !strings.Contains(setup.CA, "-----END CERTIFICATE-----") {
		return DeviceSDSetup{}, errors.New("invalid microSD Bridge setup")
	}
	if pin, err := hex.DecodeString(setup.Pin); err != nil || len(pin) != 32 {
		return DeviceSDSetup{}, errors.New("invalid microSD Bridge certificate fingerprint")
	}
	return setup, nil
}
