package main

import (
	"errors"
	"flag"
	"fmt"
	"strconv"

	"pocket32.local/pocket32/bridge/internal/bridge"
)

func runHardwareMonitor(args []string) error {
	flags := flag.NewFlagSet("hardware-monitor", flag.ContinueOnError)
	profile := flags.String("profile", "", "profile path for this Bridge instance")
	portText := flags.String("port", "", "LibreHardwareMonitor loopback port (0 disables it)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	port, err := strconv.ParseUint(*portText, 10, 16)
	if err != nil || flags.NArg() != 0 {
		return errors.New("hardware-monitor requires --port from 0 to 65535")
	}
	path, err := bridgeProfilePath(*profile)
	if err != nil {
		return err
	}
	if err := bridge.SaveHardwareMonitorPort(path, uint16(port)); err != nil {
		return err
	}
	fmt.Println("Hardware monitor preference saved. Restart the Windows Bridge to apply it.")
	return nil
}

func selectedHardwareMonitorPort(profile string, commandLine uint16, explicit, native bool) (uint16, error) {
	if !native {
		return 0, nil
	}
	if explicit {
		return commandLine, nil
	}
	return bridge.LoadHardwareMonitorPort(profile)
}
