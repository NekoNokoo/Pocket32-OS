package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"pocket32.local/pocket32/bridge/internal/bridge"
)

type launchInfo struct {
	launch     func() error
	address    string
	mode       string
	codes      bridge.Codes
	renewCodes func() (bridge.Codes, error)
	device     func() *deviceService
}

func (info launchInfo) pageURL(route string) string {
	return "http://" + info.address + route
}

func (info launchInfo) printStartup(out io.Writer, tray bool) {
	fmt.Fprintf(out, "Pocket32 Bridge (%s)\nURL=%s\n", info.mode, info.pageURL(""))
	if !tray {
		fmt.Fprintf(out, "STUDIO_CODE=%s\nDEVICE_CODE=%s\n", info.codes.Studio, info.codes.Device)
	}
	fmt.Fprintf(out, "Studio: %s\nSimulator: %s\n", info.pageURL("/studio"), info.pageURL("/simulator"))
	if service := info.activeDevice(); service != nil {
		printDeviceStartup(out, tray, service)
	}
	if tray {
		fmt.Fprintln(out, "Pairing codes are available from the notification-area menu.")
	} else {
		fmt.Fprintln(out, "Pairing codes are single-use and expire in 10 minutes.")
	}
}

func (info launchInfo) activeDevice() *deviceService {
	if info.device == nil {
		return nil
	}
	return info.device()
}

func printDeviceStartup(out io.Writer, tray bool, service *deviceService) {
	fmt.Fprintf(out, "LAN_DEVICE_URL=%s\n", service.url())
	if service.discovery != nil {
		fmt.Fprintf(out, "LAN_DEVICE_DISCOVERY=%s.local.\n", deviceServiceType)
	}
	if !tray {
		fmt.Fprintf(out, "LAN_DEVICE_CODE=%s\n", service.code)
		fmt.Fprintln(out, "LAN console commands: new-device-code, revoke-device")
	}
}

func serveWithTray(ctx context.Context, server *http.Server, listener net.Listener, showTray func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	served := make(chan error, 1)
	go func() {
		served <- server.Serve(listener)
		cancel()
	}()
	trayErr := showTray(ctx)
	shutdown, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	shutdownErr := server.Shutdown(shutdown)
	if shutdownErr != nil {
		_ = server.Close()
	}
	serveErr := <-served
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	return errors.Join(trayErr, shutdownErr, serveErr)
}
