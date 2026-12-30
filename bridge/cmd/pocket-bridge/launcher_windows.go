package main

import (
	"fmt"
	"pocket32.local/pocket32/bridge/internal/language"
	"strconv"
	"sync"

	"golang.org/x/sys/windows"
)

func launchError(err error) {
	message, _ := windows.UTF16PtrFromString(language.T("Не удалось открыть Pocket32. Если запущена старая версия Bridge, закройте её и снова откройте Pocket32.exe.\r\n\r\n") + err.Error())
	title, _ := windows.UTF16PtrFromString("Pocket32")
	_, _ = windows.MessageBox(0, message, title, windows.MB_ICONERROR)
}

func activationName(port int) *uint16 {
	name, _ := windows.UTF16PtrFromString("Local\\Pocket32.Browser.v1." + strconv.Itoa(port))
	return name
}

// A second process can ask the resident Bridge to open the browser, but never
// receives a credential. The event inherits the process token's default DACL.
func signalBrowser(port int) bool {
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, activationName(port))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(event)
	return windows.SetEvent(event) == nil
}

func watchBrowser(port int, activate func()) (func(), error) {
	event, err := windows.CreateEvent(nil, 0, 0, activationName(port))
	if err != nil {
		if event != 0 {
			windows.CloseHandle(event)
		}
		return nil, fmt.Errorf("register browser activation: %w", err)
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(event)
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			which, err := windows.WaitForMultipleObjects([]windows.Handle{stop, event}, false, windows.INFINITE)
			if err != nil || which != windows.WAIT_OBJECT_0+1 {
				return
			}
			activate()
		}
	}()
	return sync.OnceFunc(func() {
		windows.SetEvent(stop)
		<-done
		windows.CloseHandle(stop)
		windows.CloseHandle(event)
	}), nil
}
