package main

import (
	"context"
	"net"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

func TestWin32TrayWindowClosesOnCancellation(t *testing.T) {
	// Exercise the actual Win32 window and message queue without adding a
	// notification icon or opening any UI in the user's session.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	tray, cleanup, err := newTrayWindow(launchInfo{})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := tray.messageLoop(ctx); err != nil {
		t.Fatal(err)
	}
	if !tray.destroyed {
		t.Fatal("Win32 window survived message-loop shutdown")
	}
}

func TestWin32TrayStructuresMatchSDK(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("this assertion covers the shipped 64-bit Windows build")
	}
	if size := unsafe.Sizeof(winNotificationIcon{}); size != 976 {
		t.Errorf("NOTIFYICONDATAW size = %d, want 976", size)
	}
	if size := unsafe.Sizeof(winWindowClass{}); size != 72 {
		t.Errorf("WNDCLASSW size = %d, want 72", size)
	}
	if size := unsafe.Sizeof(winMessage{}); size != 48 {
		t.Errorf("MSG size = %d, want 48", size)
	}
}

func TestTrayInstanceMarkerClosesWithItsHandle(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	if trayInstanceRunning(port) {
		t.Fatal("an unrelated listener was treated as a Pocket32 tray")
	}
	closeMarker, err := registerTrayInstance(port)
	if err != nil {
		t.Fatal(err)
	}
	defer closeMarker()
	if !trayInstanceRunning(port) {
		t.Fatal("tray marker was not visible")
	}
	closeMarker()
	if trayInstanceRunning(port) {
		t.Fatal("tray marker outlived its handle")
	}
}
