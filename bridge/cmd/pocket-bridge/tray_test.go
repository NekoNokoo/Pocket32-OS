package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"pocket32.local/pocket32/bridge/internal/bridge"
)

func TestTrayStartupKeepsPairingCodesOutOfStdout(t *testing.T) {
	state := launchInfo{
		address: "127.0.0.1:47322",
		mode:    "Mock Mode",
		codes:   bridge.Codes{Studio: "fixture-studio", Device: "fixture-device"},
	}
	var output bytes.Buffer
	state.printStartup(&output, true)
	for _, code := range []string{state.codes.Studio, state.codes.Device} {
		if strings.Contains(output.String(), code) {
			t.Fatal("tray startup printed a pairing code")
		}
	}
	for _, want := range []string{"URL=http://127.0.0.1:47322", "Mock Mode"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("tray startup is missing %q", want)
		}
	}

	output.Reset()
	state.printStartup(&output, false)
	if !strings.Contains(output.String(), "STUDIO_CODE="+state.codes.Studio+"\n") ||
		!strings.Contains(output.String(), "DEVICE_CODE="+state.codes.Device+"\n") {
		t.Fatal("console startup omitted a pairing code")
	}
}

func TestTrayExitClosesHTTPListener(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})}
	err = serveWithTray(t.Context(), server, listener, func(ctx context.Context) error {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+listener.Addr().String(), nil)
		if err != nil {
			return err
		}
		client := &http.Client{Timeout: 2 * time.Second}
		response, err := client.Do(request)
		if err != nil {
			return err
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			return errors.New("HTTP server did not answer while the tray was live")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if conn, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second); err == nil {
		conn.Close()
		t.Fatal("HTTP listener still accepts connections after the tray exits")
	}
}

func TestHTTPFailureCancelsTray(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	err = serveWithTray(ctx, &http.Server{}, listener, func(ctx context.Context) error {
		<-ctx.Done()
		return context.Cause(ctx)
	})
	if !errors.Is(err, net.ErrClosed) || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("server failure did not cancel the tray: %v", err)
	}
}
