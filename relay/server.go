package relay

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Control string  `json:"control"`
	Hosts   []Route `json:"hosts"`
}

type Route struct {
	ID      string `json:"id"`
	Listen  string `json:"listen"`
	KeyHash string `json:"keySHA256"`
}

type route struct {
	net.Listener
	key         [sha256.Size]byte
	devices     chan deviceConn
	hostSlots   chan struct{}
	deviceSlots chan struct{}
}

type deviceConn struct {
	net.Conn
	closed chan struct{}
}

type Server struct {
	control net.Listener
	routes  map[string]*route
}

func Listen(config Config, certificate tls.Certificate) (*Server, error) {
	if config.Control == "" || len(config.Hosts) == 0 || len(config.Hosts) > 16 || len(certificate.Certificate) == 0 {
		return nil, errors.New("relay requires a control address, a TLS certificate and 1–16 hosts")
	}
	control, err := net.Listen("tcp", config.Control)
	if err != nil {
		return nil, fmt.Errorf("listen for Relay hosts: %w", err)
	}
	server := &Server{
		control: tls.NewListener(control, &tls.Config{
			MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate},
		}),
		routes: make(map[string]*route, len(config.Hosts)),
	}
	hashes := make(map[[sha256.Size]byte]bool, len(config.Hosts))
	for _, entry := range config.Hosts {
		key, err := hex.DecodeString(entry.KeyHash)
		if !hostID.MatchString(entry.ID) || entry.Listen == "" || server.routes[entry.ID] != nil ||
			err != nil || len(key) != sha256.Size {
			server.Close()
			return nil, errors.New("invalid or repeated Relay host route")
		}
		digest := [sha256.Size]byte(key)
		if hashes[digest] {
			server.Close()
			return nil, errors.New("each Relay host must use a separate key")
		}
		hashes[digest] = true
		listener, err := net.Listen("tcp4", entry.Listen)
		if err != nil {
			server.Close()
			return nil, fmt.Errorf("listen for Relay route %s: %w", entry.ID, err)
		}
		server.routes[entry.ID] = &route{
			Listener: listener, key: digest, devices: make(chan deviceConn),
			hostSlots: make(chan struct{}, poolSize), deviceSlots: make(chan struct{}, poolSize),
		}
	}
	return server, nil
}

func (s *Server) ControlAddr() string { return s.control.Addr().String() }

func (s *Server) DeviceAddr(id string) string {
	if route := s.routes[id]; route != nil {
		return route.Addr().String()
	}
	return ""
}

func (s *Server) Close() {
	_ = s.control.Close()
	for _, route := range s.routes {
		_ = route.Close()
	}
}

func (s *Server) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, s.Close)
	defer stop()
	results := make(chan error, len(s.routes)+1)
	go func() {
		results <- serveListener(ctx, s.control, make(chan struct{}, 16*poolSize+16), s.host)
	}()
	for _, route := range s.routes {
		go func() { results <- serveListener(ctx, route.Listener, route.deviceSlots, route.device) }()
	}
	err := <-results
	cancel()
	for range s.routes {
		<-results
	}
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func serveListener(ctx context.Context, listener net.Listener, slots chan struct{}, handle func(context.Context, net.Conn)) error {
	ctx, cancel := context.WithCancel(ctx)
	var clients sync.WaitGroup
	defer func() {
		cancel()
		clients.Wait()
	}()
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		select {
		case slots <- struct{}{}:
			clients.Go(func() {
				defer func() { <-slots }()
				defer conn.Close()
				stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
				defer stop()
				handle(ctx, conn)
			})
		default:
			_ = conn.Close()
		}
	}
}

func (s *Server) host(ctx context.Context, conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(handshakeTime))
	reader := bufio.NewReaderSize(conn, wireLimit)
	line, err := readControl(reader)
	if err != nil {
		return
	}
	fields := strings.Split(strings.TrimSuffix(line, "\n"), " ")
	if len(fields) != 3 || fields[0] != wireVersion || !validKey(fields[2]) {
		_, _ = io.WriteString(conn, deniedMessage)
		return
	}
	route := s.routes[fields[1]]
	digest := sha256.Sum256([]byte(fields[2]))
	if route == nil || subtle.ConstantTimeCompare(digest[:], route.key[:]) != 1 || reader.Buffered() != 0 {
		_, _ = io.WriteString(conn, deniedMessage)
		return
	}
	select {
	case route.hostSlots <- struct{}{}:
		defer func() { <-route.hostSlots }()
	default:
		_, _ = io.WriteString(conn, retryMessage)
		return
	}
	if _, err := io.WriteString(conn, waitMessage); err != nil {
		return
	}
	lease := time.NewTimer(25 * time.Second)
	defer lease.Stop()
	// Hosts remain silent until READY. Observe disconnects while a registration
	// is idle so the next registration can immediately reuse its slot.
	_ = conn.SetReadDeadline(time.Time{})
	idle := make(chan error, 1)
	go func() {
		_, err := reader.ReadByte()
		idle <- err
	}()
	stopWatching := func() bool {
		_ = conn.SetReadDeadline(time.Now())
		var timeout net.Error
		return errors.As(<-idle, &timeout) && timeout.Timeout()
	}
	select {
	case <-ctx.Done():
		stopWatching()
	case <-idle:
	case <-lease.C:
		if stopWatching() {
			_ = conn.SetWriteDeadline(time.Now().Add(handshakeTime))
			_, _ = io.WriteString(conn, retryMessage)
		}
	case device := <-route.devices:
		defer close(device.closed)
		if !stopWatching() {
			return
		}
		_ = conn.SetDeadline(time.Now().Add(handshakeTime))
		if _, err := io.WriteString(conn, readyMessage); err == nil {
			_ = conn.SetDeadline(time.Time{})
			splice(ctx, conn, reader, device.Conn)
		}
	}
}

func (r *route) device(ctx context.Context, conn net.Conn) {
	device := deviceConn{Conn: conn, closed: make(chan struct{})}
	wait := time.NewTimer(3 * time.Second)
	defer wait.Stop()
	select {
	case r.devices <- device:
		select {
		case <-device.closed:
		case <-ctx.Done():
		}
	case <-wait.C:
	case <-ctx.Done():
	}
}
