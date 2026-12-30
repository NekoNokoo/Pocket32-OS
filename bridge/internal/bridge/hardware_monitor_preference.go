package bridge

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"pocket32.local/pocket32/protocol"
)

const hardwareMonitorPreferenceSuffix = ".hardware-monitor.json"
const maxHardwareMonitorPreferenceBytes = 2048

type hardwareMonitorPreference struct {
	Version int    `json:"v"`
	Monitor string `json:"monitor,omitempty"`
	Port    uint16 `json:"port"`
}

func LoadHardwareMonitorPort(profile string) (uint16, error) {
	value, err := loadMonitorPreference(profile)
	return value.Port, err
}

func loadMonitorPreference(profile string) (hardwareMonitorPreference, error) {
	file, err := os.Open(profile + hardwareMonitorPreferenceSuffix)
	if errors.Is(err, os.ErrNotExist) {
		return hardwareMonitorPreference{Version: 1}, nil
	}
	if err != nil {
		return hardwareMonitorPreference{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxHardwareMonitorPreferenceBytes+1))
	if err != nil {
		return hardwareMonitorPreference{}, err
	}
	value, err := protocol.DecodeDocument[hardwareMonitorPreference](data, maxHardwareMonitorPreferenceBytes)
	if err != nil || value.Version != 1 {
		return hardwareMonitorPreference{}, errors.New("invalid saved hardware monitor preference")
	}
	return value, nil
}

func SaveHardwareMonitorPort(profile string, port uint16) error {
	value, err := loadMonitorPreference(profile)
	if err != nil {
		return err
	}
	value.Port = port
	if port == 0 {
		value.Monitor = ""
	}
	return saveMonitorPreference(profile, value)
}

func saveMonitorPreference(profile string, value hardwareMonitorPreference) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeRecord(profile+hardwareMonitorPreferenceSuffix, data)
}
