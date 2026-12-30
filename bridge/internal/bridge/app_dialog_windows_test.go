package bridge

import (
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Opt in on a desktop or in a disposable Wine bottle. Only drive this
// process's own common dialog, without moving the mouse or sending keys.
func TestManualWindowsDialog(t *testing.T) {
	if os.Getenv("POCKET32_TEST_DIALOG") != "1" {
		t.Skip("requires interactive desktop")
	}
	user := windows.NewLazySystemDLL("user32.dll")
	find := user.NewProc("FindWindowW")
	send := user.NewProc("SendMessageW")
	post := user.NewProc("PostMessageW")
	caption, _ := windows.UTF16PtrFromString("Pocket32 — Выберите приложение")
	for _, want := range []string{"", `C:\windows\system32\notepad.exe`} {
		done := make(chan bool, 1)
		go func() {
			for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				hwnd, _, _ := find.Call(0, uintptr(unsafe.Pointer(caption)))
				var pid uint32
				if hwnd == 0 {
					continue
				}
				windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
				if pid != uint32(os.Getpid()) {
					continue
				}
				visible, _, _ := user.NewProc("IsWindowVisible").Call(hwnd)
				if visible == 0 {
					continue
				}
				t.Logf("dialog for %q ready", want)
				var action uintptr = 2 // IDCANCEL
				if want != "" {
					action = 1 // IDOK
					filename, _ := windows.UTF16PtrFromString(want)
					// CDM_SETCONTROLTEXT, edt1
					send.Call(hwnd, 0x400+104, 0x480, uintptr(unsafe.Pointer(filename)))
					for _, id := range []uintptr{0x47c, 0x480} {
						field, _, _ := user.NewProc("GetDlgItem").Call(hwnd, id)
						if field != 0 {
							send.Call(field, 12, 0, uintptr(unsafe.Pointer(filename)))
						}
					}
				}
				ok, _, _ := post.Call(hwnd, 0x111, action, 0)
				t.Logf("posted %d", action)
				done <- ok != 0
				return
			}
			t.Log("no dialog")
			done <- false
		}()
		got, err := (&windowsHost{}).pickApp()
		if !<-done || err != nil || !strings.EqualFold(got, want) {
			t.Fatalf("dialog returned %q, want %q (%v)", got, want, err)
		}
	}
}
