package main

import (
	"testing"
	"time"
)

func TestBrowserActivationRoutesOnlyToRunningInstance(t *testing.T) {
	const port = 65321
	if signalBrowser(port) {
		t.Fatal("unexpected browser listener before registration")
	}
	opened := make(chan struct{}, 2)
	stop, err := watchBrowser(port, func() { opened <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	for range 2 {
		if !signalBrowser(port) {
			t.Fatal("failed to signal browser listener")
		}
		select {
		case <-opened:
		case <-time.After(time.Second):
			t.Fatal("activation lost")
		}
	}
	stop()
	if signalBrowser(port) {
		t.Fatal("browser listener remained active")
	}
}
