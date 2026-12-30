package main

import (
	"errors"
	"net"

	"golang.org/x/sys/windows"
)

func retryableDeviceBind(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "listen" &&
		(errors.Is(err, windows.WSAEADDRNOTAVAIL) || errors.Is(err, windows.WSAEADDRINUSE))
}
