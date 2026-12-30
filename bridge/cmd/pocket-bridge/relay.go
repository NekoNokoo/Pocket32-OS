package main

import (
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"

	"pocket32.local/pocket32/relay"
)

type relayOptions struct {
	control string
	public  string
	host    string
	key     string
	ca      string
}

func (options relayOptions) validate(deviceListen string, advertise bool) error {
	if options.control == "" {
		if options.public != "" || options.host != "" || options.key != "" || options.ca != "" {
			return errors.New("relay options require --relay-control")
		}
		return nil
	}
	local, err := netip.ParseAddrPort(deviceListen)
	if err != nil || !local.Addr().Is4() || !local.Addr().IsLoopback() || advertise {
		return errors.New("--relay-control requires a loopback --device-listen without mDNS")
	}
	public, err := netip.ParseAddrPort(options.public)
	if err != nil || !public.Addr().Is4() || public.Port() == 0 ||
		!(public.Addr().IsGlobalUnicast() || public.Addr().IsLoopback()) || options.host == "" || options.key == "" {
		return errors.New("--relay-control requires --relay-public IPv4:port, --relay-host and --relay-key-file")
	}
	return nil
}

func (options relayOptions) connector(target string) (*relay.Connector, error) {
	if options.control == "" {
		return nil, nil
	}
	keyFile, err := os.Open(options.key)
	if err != nil {
		return nil, fmt.Errorf("open Relay key: %w", err)
	}
	defer keyFile.Close()
	key, err := io.ReadAll(io.LimitReader(keyFile, 129))
	if err != nil || len(key) > 128 {
		return nil, errors.New("invalid Relay key file")
	}
	var roots *x509.CertPool
	if options.ca != "" {
		file, err := os.Open(options.ca)
		if err != nil {
			return nil, fmt.Errorf("open Relay CA: %w", err)
		}
		defer file.Close()
		const maxPEM = 64 * 1024
		pem, err := io.ReadAll(io.LimitReader(file, maxPEM+1))
		roots = x509.NewCertPool()
		if err != nil || len(pem) > maxPEM || !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid Relay CA file")
		}
	}
	return relay.NewConnector(options.control, target, options.host, strings.TrimSpace(string(key)), roots)
}
