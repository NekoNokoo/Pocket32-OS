package bridge

import (
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"

	"pocket32.local/pocket32/protocol"
)

const deviceLANPreferenceSuffix = ".lan.json"
const maxDeviceLANPreferenceBytes = 8 * 1024

type DeviceLANPreference struct {
	Media            bool     `json:"media,omitempty"`
	Version          int      `json:"v"`
	Listen           string   `json:"listen"`
	Actions          []string `json:"actions,omitempty"`
	ProfileSwitching bool     `json:"profileSwitching,omitempty"`
}

func LoadDeviceLANPreference(profile string) (DeviceLANPreference, error) {
	file, err := os.Open(profile + deviceLANPreferenceSuffix)
	if errors.Is(err, os.ErrNotExist) {
		return DeviceLANPreference{}, nil
	}
	if err != nil {
		return DeviceLANPreference{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxDeviceLANPreferenceBytes+1))
	if err != nil {
		return DeviceLANPreference{}, err
	}
	value, err := protocol.DecodeDocument[DeviceLANPreference](data, maxDeviceLANPreferenceBytes)
	if err != nil || value.Version != 1 {
		return DeviceLANPreference{}, errors.New("invalid saved device LAN preference")
	}
	// Older releases omitted media when disabled. Treat a missing choice as
	// the new default, while always persisting explicit false from now on.
	if value.Listen != "" && !value.Media {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return DeviceLANPreference{}, err
		}
		value.Media = fields["media"] == nil
	}
	if err := validateDeviceLANPreference(value); err != nil {
		return DeviceLANPreference{}, err
	}
	return value, nil
}

func SaveDeviceLANPreference(profile string, value DeviceLANPreference) error {
	if err := validateDeviceLANPreference(value); err != nil {
		return err
	}
	value.Version = 1
	// The strict v1 decoder requires omitempty on optional legacy fields.
	// Override it for writes so false remains distinct from a missing choice.
	data, err := json.Marshal(struct {
		DeviceLANPreference
		Media bool `json:"media"`
	}{value, value.Media})
	if err != nil {
		return err
	}
	return writeRecord(profile+deviceLANPreferenceSuffix, data)
}

func validateDeviceLANPreference(value DeviceLANPreference) error {
	if value.Listen == "" {
		if len(value.Actions) != 0 || value.ProfileSwitching || value.Media {
			return errors.New("device permissions require a LAN listener")
		}
		return nil
	}
	if _, err := ParseDeviceLANPreferenceAddress(value.Listen); err != nil {
		return err
	}
	if len(value.Actions) > maxCatalogActions {
		return errors.New("too many device action IDs")
	}
	seen := make(map[string]bool, len(value.Actions))
	for _, id := range value.Actions {
		if !actionIdentifier.MatchString(id) || seen[id] {
			return errors.New("device action IDs must be valid and unique")
		}
		seen[id] = true
	}
	return nil
}

func ParseDeviceLANPreferenceAddress(listen string) (netip.AddrPort, error) {
	address, err := netip.ParseAddrPort(listen)
	ip := address.Addr()
	if err != nil || address.Port() == 0 || !ip.Is4() || ip.As4()[0] == 0 ||
		!(ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return netip.AddrPort{}, errors.New("expected an explicit unicast IPv4 address and nonzero port")
	}
	return address, nil
}
