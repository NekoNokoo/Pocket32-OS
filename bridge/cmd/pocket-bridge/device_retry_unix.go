//go:build !windows

package main

import (
	"errors"
	"net"
	"syscall"
)

func retryableDeviceBind(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "listen" &&
		(errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.EADDRINUSE))
}
