// Package relay carries a device's end-to-end TLS connection to a Bridge.
package relay

import (
	"bufio"
	"context"
	"io"
	"net"
	"regexp"
	"strings"
	"time"
)

const (
	wireVersion   = "P32R/1"
	waitMessage   = wireVersion + " WAIT\n"
	readyMessage  = wireVersion + " READY\n"
	retryMessage  = wireVersion + " RETRY\n"
	deniedMessage = wireVersion + " DENIED\n"
	wireLimit     = 256
	handshakeTime = 5 * time.Second
	poolSize      = 4
)

var hostID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func validKey(key string) bool {
	if len(key) != 64 {
		return false
	}
	return strings.IndexFunc(key, func(c rune) bool { return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') }) == -1
}

func readControl(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadSlice('\n')
	return string(line), err
}

type streamReader struct {
	conn   net.Conn
	source io.Reader
}

func (r streamReader) Read(bytes []byte) (int, error) {
	_ = r.conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	return r.source.Read(bytes)
}

type streamWriter struct{ conn net.Conn }

func (w streamWriter) Write(bytes []byte) (int, error) {
	_ = w.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return w.conn.Write(bytes)
}

func splice(ctx context.Context, peer net.Conn, buffered *bufio.Reader, local net.Conn) {
	closeBoth := func() {
		_ = peer.SetDeadline(time.Now())
		_ = local.SetDeadline(time.Now())
		_ = peer.Close()
		_ = local.Close()
	}
	stop := context.AfterFunc(ctx, closeBoth)
	defer stop()
	done := make(chan struct{}, 2)
	forward := func(destination, source net.Conn, reader io.Reader) {
		_, _ = io.Copy(streamWriter{destination}, streamReader{source, reader})
		done <- struct{}{}
	}
	go forward(local, peer, buffered)
	go forward(peer, local, local)
	<-done
	closeBoth()
	<-done
}
