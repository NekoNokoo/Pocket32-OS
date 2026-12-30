package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"pocket32.local/pocket32/bridge/internal/bridge"
	"pocket32.local/pocket32/web"
)

// The GUI build sets this at link time. Keep CLI flags for scripts and diagnostics.
var launchMode = "console"

func main() {
	if err := run(); err != nil {
		if launchMode == "browser" {
			launchError(err)
			os.Exit(1)
		}
		log.Fatal(err)
	}
}

func run() error {
	disposeInstallMarker, err := registerInstalledBridge()
	if err != nil {
		return err
	}
	defer disposeInstallMarker()

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "desktop-updates":
			return desktopUpdates(os.Args[2:])
		case "device-wizard":
			return runWizard(os.Args[2:])
		case "device-setup":
			return runDeviceSetup(os.Args[2:])
		case "device-lan":
			return runDeviceLAN(os.Args[2:])
		case "action-add":
			return runActionAdd(os.Args[2:])
		case "hardware-monitor":
			return runHardwareMonitor(os.Args[2:])
		}
	}
	mock := flag.Bool("mock", false, "enable synthetic telemetry and diagnostic actions")
	port := flag.Int("port", 47322, "loopback port (0 selects a free port)")
	path := flag.String("profile", "", "path for the active profile")
	actions := flag.String("actions", "", "path to the native Windows action catalog")
	monitorPort := flag.Uint("hardware-monitor-port", 0, "read LibreHardwareMonitor JSON on this Windows loopback port (0 disables it)")
	open := flag.Bool("open", false, "open Pocket Studio (desktop app if installed next to a tray Bridge)")
	tray := flag.Bool("tray", launchMode == "browser", "run in the Windows notification area")
	browser := flag.Bool("browser", launchMode == "browser" && len(os.Args) == 1, "open authenticated local Studio in the default browser")
	var device deviceOptions
	flag.StringVar(&device.listen, "device-listen", "", "device-only WSS listen address (explicit IPv4:port)")
	flag.StringVar(&device.cert, "device-tls-cert", "", "PEM certificate chain for the device listener")
	flag.StringVar(&device.key, "device-tls-key", "", "PEM private key for the device listener")
	flag.BoolVar(&device.managedTLS, "device-tls-managed", false, "use the TLS identity prepared by device-setup")
	deviceProfileSwitching := flag.Bool("device-profile-switching", false, "allow the paired LAN device to activate published profiles")
	flag.StringVar(&device.update, "device-update-package", "", "locally selected signed Pocket32 .p32u package for the device listener")
	flag.BoolVar(&device.advertise, "device-advertise", false, "publish the device WSS listener via mDNS")
	flag.StringVar(&device.relay.control, "relay-control", "", "Pocket Relay host registration endpoint (hostname:port)")
	flag.StringVar(&device.relay.public, "relay-public", "", "device-facing Relay address (IPv4:port)")
	flag.StringVar(&device.relay.host, "relay-host", "", "host ID configured on Pocket Relay")
	flag.StringVar(&device.relay.key, "relay-key-file", "", "private file containing the Relay host routing key")
	flag.StringVar(&device.relay.ca, "relay-ca", "", "optional PEM CA for the Relay control endpoint")
	flag.Func("device-allow-action", "allow this catalog action over LAN (repeatable)", func(id string) error {
		device.allowed = append(device.allowed, id)
		return nil
	})
	flag.Parse()
	if *monitorPort > 65535 || (*monitorPort != 0 && (*mock || runtime.GOOS != "windows")) {
		return fmt.Errorf("--hardware-monitor-port requires native Windows mode and a port from 1 to 65535")
	}
	var explicitLAN, explicitDeviceFlags, explicitProfileSwitching, explicitMonitorPort bool
	flag.Visit(func(setting *flag.Flag) {
		name := setting.Name
		if name == "device-listen" || name == "device-tls-managed" || name == "device-tls-cert" ||
			name == "device-tls-key" || strings.HasPrefix(name, "relay-") {
			explicitLAN = true
		}
		if strings.HasPrefix(name, "device-") || strings.HasPrefix(name, "relay-") {
			explicitDeviceFlags = true
		}
		if name == "device-profile-switching" {
			explicitProfileSwitching = true
		}
		if name == "hardware-monitor-port" {
			explicitMonitorPort = true
		}
	})
	if *tray && runtime.GOOS != "windows" {
		return fmt.Errorf("--tray is available only on Windows")
	}
	requestedAddress := net.JoinHostPort("127.0.0.1", strconv.Itoa(*port))
	if *browser && !explicitDeviceFlags && !explicitMonitorPort && *port > 0 && signalBrowser(*port) {
		return nil
	}
	reopenTray := *tray && *open && *port > 0
	reopen := func() error {
		if explicitDeviceFlags || explicitMonitorPort {
			return fmt.Errorf("restart the tray Bridge to change device-listener or hardware-monitor settings")
		}
		return openStudio(requestedAddress, true)
	}
	if reopenTray && trayInstanceRunning(*port) {
		return reopen()
	}
	profilePath, err := bridgeProfilePath(*path)
	if err != nil {
		return err
	}
	hardwarePort, err := selectedHardwareMonitorPort(profilePath, uint16(*monitorPort), explicitMonitorPort,
		!*mock && runtime.GOOS == "windows")
	if err != nil {
		log.Printf("read saved hardware monitor preference: %v", err)
	}
	var host bridge.HostAdapter = bridge.MockHost{}
	modeLabel := "Mock Mode"
	if *mock {
		if *actions != "" {
			return fmt.Errorf("--actions requires native Windows mode")
		}
	} else {
		native, err := bridge.NewNativeHost(*actions, hardwarePort)
		if err != nil {
			return err
		}
		host = native
		modeLabel = "Windows Mode"
	}
	savedLAN, err := device.applySavedLAN(profilePath, explicitLAN)
	if err != nil {
		log.Printf("read saved device LAN preference: %v", err)
	}
	if explicitProfileSwitching {
		device.profileSwitching = *deviceProfileSwitching
	}
	if _, err := device.address(); err != nil {
		return err
	}
	files := web.Site()
	if _, err := fs.Stat(files, "index.html"); err != nil {
		return fmt.Errorf("open UI bundle: build it with npm --prefix studio run build: %w", err)
	}
	store, err := bridge.OpenStore(profilePath)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", requestedAddress)
	if err != nil {
		if *browser && !explicitDeviceFlags && !explicitMonitorPort && *port > 0 {
			// A second double-click can arrive while the first process is still starting.
			for range 20 {
				time.Sleep(100 * time.Millisecond)
				if signalBrowser(*port) {
					return nil
				}
			}
		}
		if reopenTray && trayInstanceRunning(*port) {
			return reopen()
		}
		return err
	}
	defer listener.Close()
	if runtime.GOOS == "windows" && launchMode == "browser" && !*mock {
		if done, err := checkClientUpdate(listener); done {
			return err
		}
	}
	address := listener.Addr().String()
	handler, codes, err := bridge.New(address, store, host, files)
	if err != nil {
		return err
	}
	server := newHTTPServer(handler)
	network, err := device.open(handler)
	retryLAN := false
	if err != nil {
		if !savedLAN {
			return err
		}
		log.Printf("start saved device LAN listener: %v", err)
		retryLAN = retryableDeviceBind(err)
	}
	if network != nil {
		defer network.endpoint.Close()
		defer network.listener.Close()
		if network.discovery != nil {
			defer network.discovery.Shutdown()
		}
	}
	var activeDevice atomic.Pointer[deviceService]
	activeDevice.Store(network)
	info := launchInfo{address: address, mode: modeLabel, codes: codes, renewCodes: handler.RenewPairingCodes}
	info.launch = func() error {
		url, err := handler.StudioLaunchURL()
		if err != nil {
			return err
		}
		return openBrowser(url)
	}
	activate := func() {
		if err := info.launch(); err != nil {
			launchError(err)
		}
	}
	stopActivation, err := watchBrowser(listener.Addr().(*net.TCPAddr).Port, activate)
	if err != nil {
		return err
	}
	defer stopActivation()
	if network != nil || retryLAN {
		info.device = activeDevice.Load
	}
	ready := func() {
		if *tray && !explicitMonitorPort {
			go func() {
				if err := handler.StartCompanion(); err != nil {
					log.Print("LibreHardwareMonitor did not start")
				}
			}()
		}
		info.printStartup(os.Stdout, *tray)
		if *browser {
			activate()
		} else if *open {
			if err := openStudio(info.address, *tray); err != nil {
				log.Printf("open Studio: %v", err)
			}
		}
	}
	if *tray {
		dispose, err := registerTrayInstance(listener.Addr().(*net.TCPAddr).Port)
		if err != nil {
			return err
		}
		defer dispose()
	}
	if *tray || network != nil || retryLAN {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		var retryDone chan struct{}
		localReady := func() {
			ready()
			if !retryLAN {
				return
			}
			retryDone = make(chan struct{})
			go func(done chan struct{}) {
				defer close(done)
				openDevice := func() (*deviceService, error) { return device.open(handler) }
				if err := startDelayedDeviceListener(ctx, openDevice, func(service *deviceService) {
					activeDevice.Store(service)
					if service != nil {
						printDeviceStartup(os.Stdout, *tray, service)
					}
				}); err != nil {
					log.Printf("start delayed device LAN listener: %v", err)
				}
			}(retryDone)
		}
		local := func(ctx context.Context) error {
			return serveWithTray(ctx, server, listener, func(ctx context.Context) error {
				if *tray {
					return runTray(ctx, info, localReady)
				}
				localReady()
				if info.device != nil {
					go deviceConsole(os.Stdin, os.Stdout, info.device)
				}
				<-ctx.Done()
				return nil
			})
		}
		if network != nil {
			return network.run(ctx, local)
		}
		err := local(ctx)
		if retryDone != nil {
			stop()
			<-retryDone
		}
		return err
	}
	ready()
	return server.Serve(listener)
}

func newHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler: handler, ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 8 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 8 * 1024,
	}
}
