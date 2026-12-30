package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"pocket32.local/pocket32/relay"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	path := flag.String("config", "", "JSON configuration with host routes")
	certificate := flag.String("tls-cert", "", "TLS certificate chain for Bridge registrations")
	key := flag.String("tls-key", "", "TLS private key for Bridge registrations")
	flag.Parse()
	if *path == "" || *certificate == "" || *key == "" {
		return errors.New("provide --config, --tls-cert and --tls-key")
	}
	config, err := readConfig(*path)
	if err != nil {
		return err
	}
	identity, err := tls.LoadX509KeyPair(*certificate, *key)
	if err != nil {
		return fmt.Errorf("load Relay TLS identity: %w", err)
	}
	server, err := relay.Listen(config, identity)
	if err != nil {
		return err
	}
	defer server.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Printf("RELAY_CONTROL=%s\n", server.ControlAddr())
	for _, host := range config.Hosts {
		fmt.Printf("RELAY_ROUTE %s=%s\n", host.ID, server.DeviceAddr(host.ID))
	}
	return server.Serve(ctx)
}

func readConfig(path string) (relay.Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return relay.Config{}, err
	}
	defer file.Close()
	const maxConfig = 32 * 1024
	data, err := io.ReadAll(io.LimitReader(file, maxConfig+1))
	if err != nil {
		return relay.Config{}, err
	}
	if len(data) > maxConfig {
		return relay.Config{}, errors.New("Relay config is too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config relay.Config
	if err := decoder.Decode(&config); err != nil {
		return relay.Config{}, fmt.Errorf("parse Relay config: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return relay.Config{}, errors.New("invalid trailing content in Relay config")
	}
	return config, nil
}
