package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"pocket32.local/pocket32/bridge/internal/bridge"
)

func runDeviceLAN(args []string) error {
	const usage = "usage: device-lan enable --listen IPv4:port [--allow-action ID] [--profile-switching] [--profile file] | device-lan media-on|media-off [--profile file] | device-lan disable [--profile file] | device-lan check --card folder [--profile file]"
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println(usage)
		return nil
	}
	if len(args) < 1 || (args[0] != "enable" && args[0] != "disable" && args[0] != "check" && args[0] != "media-on" && args[0] != "media-off") {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("device-lan "+args[0], flag.ContinueOnError)
	profile := flags.String("profile", "", "profile path for this Bridge instance")
	var pref bridge.DeviceLANPreference
	var card string
	if args[0] == "check" {
		flags.StringVar(&card, "card", "", "root of the mounted microSD card")
	}
	if args[0] == "enable" {
		flags.StringVar(&pref.Listen, "listen", "", "device-only WSS address (IPv4:port)")
		flags.BoolVar(&pref.ProfileSwitching, "profile-switching", false, "let the paired device activate saved profiles")
		flags.Func("allow-action", "allow this local catalog ID over LAN (repeatable)", func(id string) error {
			pref.Actions = append(pref.Actions, id)
			return nil
		})
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || (args[0] == "enable" && pref.Listen == "") || (args[0] == "check" && card == "") {
		return errors.New(usage)
	}
	path, err := bridgeProfilePath(*profile)
	if err != nil {
		return err
	}
	if args[0] == "media-on" || args[0] == "media-off" {
		saved, err := bridge.LoadDeviceLANPreference(path)
		if err != nil {
			return err
		}
		if saved.Listen == "" {
			return errors.New("enable device LAN before configuring media")
		}
		saved.Media = args[0] == "media-on"
		if err := bridge.SaveDeviceLANPreference(path, saved); err != nil {
			return err
		}
		fmt.Println("Device media permission saved. Restart Bridge to apply it.")
		return nil
	}
	var base string
	if pref.Listen != "" || card != "" {
		base, err = os.UserConfigDir()
		if err != nil {
			return err
		}
	}
	if card != "" {
		address, err := checkDeviceLAN(context.Background(), path, card, base)
		if err != nil {
			return err
		}
		fmt.Printf("MicroSD address and TLS verified. Pocket32 Bridge answered on wss://%s/ws\n", address)
		return nil
	}
	if args[0] == "enable" {
		saved, err := bridge.LoadDeviceLANPreference(path)
		if err != nil {
			return err
		}
		pref.Media = saved.Listen == "" || saved.Media
	}
	if err := configureDeviceLAN(path, pref, base); err != nil {
		return err
	}
	fmt.Println("Device LAN preference saved. Restart Bridge to apply it.")
	return nil
}

func bridgeProfilePath(path string) (string, error) {
	if path != "" {
		return path, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Pocket32", "profile.json"), nil
}

func configureDeviceLAN(profile string, pref bridge.DeviceLANPreference, base string) error {
	if pref.Listen != "" {
		address, err := bridge.ParseDeviceLANPreferenceAddress(pref.Listen)
		if err != nil {
			return err
		}
		if _, _, err := loadManagedDeviceIdentity(managedDeviceIdentity(base, address.Addr()), address.Addr()); err != nil {
			return fmt.Errorf("prepare a valid TLS identity with device-setup for %s first: %w", address.Addr(), err)
		}
		pref.Listen = address.String()
	}
	return bridge.SaveDeviceLANPreference(profile, pref)
}

func (options *deviceOptions) applySavedLAN(profile string, explicit bool) (bool, error) {
	if explicit {
		return false, nil
	}
	pref, err := bridge.LoadDeviceLANPreference(profile)
	if err != nil || pref.Listen == "" {
		return false, err
	}
	options.listen = pref.Listen
	options.managedTLS = true
	if options.allowed == nil {
		options.allowed = pref.Actions
		options.savedActions = true
		options.media = pref.Media
	}
	options.profileSwitching = pref.ProfileSwitching
	return true, nil
}
