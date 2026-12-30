//go:build !windows

package main

import (
	"context"
	"errors"
	"log"
)

func runTray(context.Context, launchInfo, func()) error {
	return errors.New("--tray is available only on Windows")
}

func registerInstalledBridge() (func(), error) {
	return func() {}, nil
}

func registerTrayInstance(int) (func(), error) {
	return func() {}, nil
}

func trayInstanceRunning(int) bool {
	return false
}

func launchError(err error)                    { log.Printf("open Pocket32: %v", err) }
func signalBrowser(int) bool                   { return false }
func watchBrowser(int, func()) (func(), error) { return func() {}, nil }
