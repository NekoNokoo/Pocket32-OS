package main

import (
	"errors"
	"net/netip"
	"os"
	"pocket32.local/pocket32/bridge/internal/bridge"
)

func runWizard(args []string) error {
	if len(args) != 3 {
		return errors.New("invalid setup request")
	}
	ip, err := netip.ParseAddr(args[0])
	if err != nil {
		return err
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	return prepareWizard(base, args[2], args[1], ip)
}

// Keep existing permissions and port when an address changes. Never overwrite
// another setup file or touch a slot, image or backup.
func prepareWizard(base, profile, card string, ip netip.Addr) error {
	if !ip.Is4() || !ip.IsPrivate() {
		return errors.New("select a private IPv4 address")
	}
	pref, err := bridge.LoadDeviceLANPreference(profile)
	if err != nil {
		return err
	}
	port := uint16(47323)
	if pref.Listen != "" {
		addr, err := bridge.ParseDeviceLANPreferenceAddress(pref.Listen)
		if err != nil {
			return err
		}
		port = addr.Port()
	} else {
		pref.Media = true
	}
	if _, err := prepareDeviceCard(base, card, ip, port); err != nil {
		return err
	}
	pref.Listen = netip.AddrPortFrom(ip, port).String()
	return configureDeviceLAN(profile, pref, base)
}
