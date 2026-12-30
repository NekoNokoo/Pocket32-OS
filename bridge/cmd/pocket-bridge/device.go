package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/hashicorp/mdns"
	"pocket32.local/pocket32/bridge/internal/bridge"
	"pocket32.local/pocket32/relay"
)

type deviceOptions struct {
	listen           string
	cert             string
	key              string
	managedTLS       bool
	allowed          []string
	savedActions     bool
	media            bool
	advertise        bool
	update           string
	profileSwitching bool
	relay            relayOptions
}

func (options deviceOptions) address() (string, error) {
	if err := options.relay.validate(options.listen, options.advertise); err != nil {
		return "", err
	}
	if options.listen == "" {
		if options.profileSwitching {
			return "", errors.New("--device-profile-switching requires --device-listen")
		}
		if options.update != "" {
			return "", errors.New("--device-update-package requires --device-listen")
		}
		if options.advertise {
			return "", errors.New("--device-advertise requires --device-listen")
		}
		if options.cert != "" || options.key != "" || options.managedTLS || len(options.allowed) != 0 {
			return "", errors.New("device TLS and actions require --device-listen")
		}
		return "", nil
	}
	if options.managedTLS && (options.cert != "" || options.key != "") {
		return "", errors.New("--device-tls-managed cannot be combined with manual certificate files")
	}
	if !options.managedTLS && (options.cert == "" || options.key == "") {
		return "", errors.New("--device-listen requires --device-tls-managed or both --device-tls-cert and --device-tls-key")
	}
	host, port, err := net.SplitHostPort(options.listen)
	ip, ipErr := netip.ParseAddr(host)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || ipErr != nil || !isDeviceIPv4(ip) || portErr != nil {
		return "", errors.New("--device-listen requires an explicit unicast IPv4 address and port")
	}
	if options.advertise && ip.IsLoopback() {
		return "", errors.New("--device-advertise requires a non-loopback interface")
	}
	return net.JoinHostPort(ip.String(), strconv.FormatUint(number, 10)), nil
}

func isDeviceIPv4(ip netip.Addr) bool {
	return ip.Is4() && (ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

type deviceService struct {
	endpoint  *bridge.DeviceEndpoint
	api       *http.Server
	listener  net.Listener
	code      string
	discovery *mdns.Server
	address   string
	connector *relay.Connector
}

func (options deviceOptions) open(server *bridge.Server) (*deviceService, error) {
	address, err := options.address()
	if err != nil || address == "" {
		return nil, err
	}
	certificateAddress := address
	if options.relay.public != "" {
		certificateAddress = options.relay.public
	}
	host, _, _ := net.SplitHostPort(certificateAddress)
	pair, err := options.loadTLS(host)
	if err != nil {
		return nil, fmt.Errorf("load device TLS key pair: %w", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("parse device TLS certificate: %w", err)
	}
	if err := leaf.VerifyHostname(host); err != nil {
		return nil, fmt.Errorf("device TLS certificate must match the device-facing IP in its SAN: %w", err)
	}
	if now := time.Now(); now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return nil, errors.New("device TLS certificate is outside its validity period")
	}
	var update *bridge.DeviceUpdatePackage
	if options.update != "" {
		update, err = bridge.OpenDeviceUpdatePackage(options.update)
		if err != nil {
			return nil, fmt.Errorf("open device update package: %w", err)
		}
	}
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return nil, fmt.Errorf("listen for device: %w", err)
	}
	connector, err := options.relay.connector(listener.Addr().String())
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	publicAddress := listener.Addr().String()
	if options.relay.public != "" {
		publicAddress = options.relay.public
	}
	managedListen := ""
	if options.savedActions {
		managedListen = options.listen
	}
	endpoint, code, err := server.NewDeviceEndpointWithOptions(publicAddress, bridge.DeviceEndpointOptions{
		Actions: options.allowed, Media: options.media, Update: update, ProfileSwitching: options.profileSwitching,
		SkipUnavailableActions: options.savedActions, ManagedListen: managedListen,
		CertificateFingerprint: sha256.Sum256(leaf.Raw),
	})
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	api := newHTTPServer(endpoint)
	api.TLSConfig = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"http/1.1"},
		Certificates: []tls.Certificate{pair},
	}
	service := &deviceService{endpoint: endpoint, api: api, listener: listener, code: code, address: publicAddress, connector: connector}
	if options.advertise {
		service.discovery, err = startDeviceDiscovery(listener.Addr().(*net.TCPAddr), leaf.Raw)
		if err != nil {
			_ = endpoint.Close()
			_ = listener.Close()
			return nil, fmt.Errorf("advertise device endpoint: %w", err)
		}
	}
	return service, nil
}

func (options deviceOptions) loadTLS(host string) (tls.Certificate, error) {
	if !options.managedTLS {
		return tls.LoadX509KeyPair(options.cert, options.key)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return tls.Certificate{}, err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return tls.Certificate{}, err
	}
	path := managedDeviceIdentity(base, ip)
	pair, _, err := loadManagedDeviceIdentity(path, ip)
	if errors.Is(err, os.ErrNotExist) {
		return tls.Certificate{}, fmt.Errorf("run device-setup for %s first: %w", ip, err)
	}
	return pair, err
}

func (service *deviceService) url() string {
	return "wss://" + service.address + "/ws"
}

func (service *deviceService) run(ctx context.Context, local func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	served := make(chan error, 1)
	go func() {
		bounded := &deviceListener{Listener: service.listener, slots: make(chan struct{}, 8)}
		served <- service.api.Serve(tls.NewListener(bounded, service.api.TLSConfig))
		cancel()
	}()
	var connectorDone chan struct{}
	if service.connector != nil {
		connectorDone = make(chan struct{})
		go func() {
			defer close(connectorDone)
			service.connector.Run(ctx, func(err error) { log.Printf("Pocket Relay: %v", err) })
		}()
	}
	localErr := local(ctx)
	cancel()
	if connectorDone != nil {
		<-connectorDone
	}
	deviceErr := service.endpoint.Close()
	closeErr := service.api.Close()
	// Close also covers a cancellation before Serve registered the listener.
	_ = service.listener.Close()
	serverErr := <-served
	if errors.Is(serverErr, http.ErrServerClosed) {
		serverErr = nil
	}
	return errors.Join(localErr, closeErr, serverErr, deviceErr)
}

func deviceConsole(input io.Reader, output io.Writer, activeDevice func() *deviceService) {
	reader := bufio.NewScanner(input)
	for reader.Scan() {
		command := reader.Text()
		if command != "new-device-code" && command != "revoke-device" {
			continue
		}
		service := activeDevice()
		if service == nil {
			fmt.Fprintln(output, "Device LAN listener is not available.")
			continue
		}
		switch command {
		case "new-device-code":
			if code, err := service.endpoint.RenewCode(); err == nil {
				fmt.Fprintf(output, "LAN_DEVICE_CODE=%s\n", code)
			} else {
				fmt.Fprintln(output, "Could not generate a device pairing code.")
			}
		case "revoke-device":
			if err := service.endpoint.Revoke(); err != nil {
				fmt.Fprintln(output, "Could not revoke device pairing.")
			} else {
				fmt.Fprintln(output, "LAN_DEVICE_REVOKED")
			}
		}
	}
}

// Bound connections before the TLS handshake, including sockets that never upgrade.
type deviceListener struct {
	net.Listener
	slots chan struct{}
}

func (listener *deviceListener) Accept() (net.Conn, error) {
	for {
		conn, err := listener.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case listener.slots <- struct{}{}:
			return &deviceConn{Conn: conn, slots: listener.slots}, nil
		default:
			_ = conn.Close()
		}
	}
}

type deviceConn struct {
	net.Conn
	slots chan struct{}
	once  sync.Once
}

func (conn *deviceConn) Close() error {
	err := conn.Conn.Close()
	conn.once.Do(func() { <-conn.slots })
	return err
}
