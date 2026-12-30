package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"pocket32.local/pocket32/bridge/internal/clientupdate"
)

// Called by the native dialog, never by the device or a browser payload.
func desktopUpdates(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	if len(args) == 1 && args[0] == "status" {
		fmt.Println(clientupdate.Build)
		fmt.Println(clientupdate.Source(dir))
		return nil
	}
	if len(args) == 1 && args[0] == "disable" {
		return clientupdate.SetSource(dir, "")
	}
	if len(args) != 2 || args[0] != "enable" || strings.TrimSpace(args[1]) == "" {
		return errors.New("invalid update source")
	}
	source := strings.TrimSpace(args[1])
	if _, err := os.Stat(filepath.Join(dir, "Pocket32-Bridge-win64.exe")); err != nil {
		return errors.New("portable edition required")
	}
	pending, err := clientupdate.Enable(dir, source)
	if err != nil {
		return err
	}
	if pending {
		fmt.Println("pending")
	} else {
		fmt.Println("current")
	}
	return nil
}

// We own the primary listener here. Do not touch the running tray on a
// second launch. Updates are limited to the portable launcher.
func checkClientUpdate(listener net.Listener) (bool, error) {
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), "Pocket32.exe") {
		return false, nil
	}
	dir := filepath.Dir(exe)
	source := clientupdate.Source(dir)
	if source == "" {
		return false, nil
	}
	applied, err := clientupdate.Apply(dir)
	if err != nil {
		log.Print("Could not install staged update. Continuing with the current client.")
	}
	if applied {
		if err := listener.Close(); err != nil {
			return true, err
		}
		child := exec.Command(exe, os.Args[1:]...)
		if err := child.Start(); err != nil {
			return true, err
		}
		return true, child.Process.Release()
	}
	go func() {
		if _, err := clientupdate.Download(dir, source); err != nil {
			log.Print("Desktop update check unavailable")
		}
	}()
	return false, nil
}
