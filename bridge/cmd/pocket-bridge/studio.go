package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
)

func openStudio(address string, desktop bool) error {
	if desktop && runtime.GOOS == "windows" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		return openDesktopStudio(exe, address, openBrowser)
	}
	return openBrowser("http://" + address + "/studio")
}

func openDesktopStudio(bridgeExe, address string, browse func(string) error) error {
	path, args, err := desktopStudioCommand(bridgeExe, address)
	if err != nil {
		return err
	}
	url := "http://" + address + "/studio"
	if path == "" {
		return browse(url)
	}
	child := exec.Command(path, args...)
	if err := child.Start(); err != nil {
		if browserErr := browse(url); browserErr != nil {
			return errors.Join(fmt.Errorf("launch Pocket32-Studio.exe: %w", err), browserErr)
		}
		return nil
	}
	return child.Process.Release()
}

func desktopStudioCommand(bridgeExe, address string) (string, []string, error) {
	host, port, err := net.SplitHostPort(address)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || host != "127.0.0.1" || portErr != nil || number == 0 {
		return "", nil, fmt.Errorf("invalid Studio loopback address: %q", address)
	}
	studio := filepath.Join(filepath.Dir(bridgeExe), "Pocket32-Studio.exe")
	info, err := os.Stat(studio)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("Pocket32-Studio.exe is not a regular file")
	}
	return studio, []string{"--port", strconv.FormatUint(number, 10)}, nil
}
