package relay

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

type Connector struct {
	control string
	target  string
	host    string
	key     string
	roots   *x509.CertPool
}

func NewConnector(control, target, host, key string, roots *x509.CertPool) (*Connector, error) {
	controlHost, controlPort, err := net.SplitHostPort(control)
	port, portErr := strconv.ParseUint(controlPort, 10, 16)
	local, localErr := netip.ParseAddrPort(target)
	if err != nil || controlHost == "" || portErr != nil || port == 0 ||
		localErr != nil || !local.Addr().IsLoopback() || local.Port() == 0 || !hostID.MatchString(host) || !validKey(key) {
		return nil, errors.New("relay requires a control address, a loopback target, a host ID and a 256-bit key")
	}
	return &Connector{control: control, target: target, host: host, key: key, roots: roots}, nil
}

func (c *Connector) Run(ctx context.Context, report func(error)) {
	var workers sync.WaitGroup
	var reportMu sync.Mutex
	var lastReport time.Time
	for range poolSize {
		workers.Go(func() {
			backoff := 250 * time.Millisecond
			for ctx.Err() == nil {
				err := c.connect(ctx)
				if err != nil && ctx.Err() == nil {
					reportMu.Lock()
					if report != nil && time.Since(lastReport) >= 30*time.Second {
						report(err)
						lastReport = time.Now()
					}
					reportMu.Unlock()
				}
				if err == nil {
					backoff = 250 * time.Millisecond
				}
				timer := time.NewTimer(backoff)
				select {
				case <-timer.C:
				case <-ctx.Done():
					timer.Stop()
					return
				}
				if err != nil {
					backoff = min(2*backoff, 5*time.Second)
				}
			}
		})
	}
	workers.Wait()
}

func (c *Connector) connect(ctx context.Context) error {
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: handshakeTime},
		Config:    &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.roots},
	}
	conn, err := dialer.DialContext(ctx, "tcp", c.control)
	if err != nil {
		return fmt.Errorf("connect to Relay: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(handshakeTime))
	if _, err := fmt.Fprintf(conn, "%s %s %s\n", wireVersion, c.host, c.key); err != nil {
		return err
	}
	reader := bufio.NewReaderSize(conn, wireLimit)
	status, err := readControl(reader)
	if err != nil {
		return err
	}
	if status == retryMessage {
		return nil
	}
	if status != waitMessage {
		return errors.New("Relay rejected the host registration")
	}
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	status, err = readControl(reader)
	if err != nil {
		return err
	}
	if status == retryMessage {
		return nil
	}
	if status != readyMessage {
		return errors.New("unexpected Relay response")
	}
	local, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp", c.target)
	if err != nil {
		return fmt.Errorf("connect to local device listener: %w", err)
	}
	defer local.Close()
	_ = conn.SetDeadline(time.Time{})
	splice(ctx, conn, reader, local)
	return nil
}
