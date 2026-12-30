package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"pocket32.local/pocket32/bridge/internal/language"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	wmNull        = 0x0000
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmEndSession  = 0x0016
	wmContextMenu = 0x007B
	wmTrayIcon    = 0x8001 // WM_APP + 1

	ninSelect    = 0x0400
	ninKeySelect = 0x0401

	nimAdd        = 0
	nimDelete     = 2
	nimSetFocus   = 3
	nimSetVersion = 4

	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04
	nifShowTip = 0x80

	trayIconID       = 1
	notifyVersion4   = 4
	idiApplication   = 32512
	mbIconError      = 0x10
	mbIconInfo       = 0x40
	tpmRightButton   = 0x0002
	tpmNoNotify      = 0x0080
	tpmReturnCmd     = 0x0100
	trayOpenStudio   = 1
	trayOpenSim      = 2
	trayShowPairing  = 3
	trayExit         = 4
	trayDevicePair   = 5
	trayDeviceRevoke = 6
)

// These structs follow WNDCLASSW, MSG, NOTIFYICONDATAW and
// NOTIFYICONIDENTIFIER from the Windows SDK.
type winWindowClass struct {
	style                   uint32
	windowProc              uintptr
	classExtra, windowExtra int32
	instance, icon, cursor  uintptr
	background              uintptr
	menuName, className     *uint16
}

type winMessage struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	point          winPoint
	private        uint32
}

type winPoint struct{ x, y int32 }

type winNotificationIcon struct {
	size      uint32
	hwnd      uintptr
	id        uint32
	flags     uint32
	callback  uint32
	icon      uintptr
	tip       [128]uint16
	state     uint32
	stateMask uint32
	info      [256]uint16
	version   uint32
	infoTitle [64]uint16
	infoFlags uint32
	guid      syscall.GUID
	balloon   uintptr
}

type winNotificationIconID struct {
	size uint32
	hwnd uintptr
	id   uint32
	guid syscall.GUID
}

type winTray struct {
	info          launchInfo
	user          *syscall.LazyDLL
	shell         *syscall.LazyDLL
	defWindowProc *syscall.LazyProc
	hwnd          uintptr
	menu          uintptr
	taskbarReady  uint32
	icon          winNotificationIcon
	iconAdded     bool
	running       bool
	destroyed     bool
	busy          bool
}

func runTray(ctx context.Context, info launchInfo, ready func()) error {
	if ctx.Err() != nil {
		return nil
	}
	// Window creation, message dispatch and destruction all belong to one thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	tray, closeWindow, err := newTrayWindow(info)
	if err != nil {
		return err
	}
	defer closeWindow()
	if err := tray.createMenu(); err != nil {
		return err
	}
	defer tray.user.NewProc("DestroyMenu").Call(tray.menu)
	if err := tray.addInitialIcon(ctx); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	ready()
	detachPrivateConsole()
	return tray.messageLoop(ctx)
}

func newTrayWindow(info launchInfo) (*winTray, func(), error) {
	user, err := windowsSystemDLL("user32.dll")
	if err != nil {
		return nil, nil, err
	}
	shell, err := windowsShell()
	if err != nil {
		return nil, nil, err
	}
	instance, _, err := kernel32.NewProc("GetModuleHandleW").Call(0)
	if instance == 0 {
		return nil, nil, fmt.Errorf("GetModuleHandleW: %w", err)
	}
	taskbarCreated := syscall.StringToUTF16Ptr("TaskbarCreated")
	ready, _, err := user.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(taskbarCreated)))
	if ready == 0 {
		return nil, nil, fmt.Errorf("RegisterWindowMessageW: %w", err)
	}
	tray := &winTray{info: info, user: user, shell: shell, defWindowProc: user.NewProc("DefWindowProcW"), taskbarReady: uint32(ready)}
	class := winWindowClass{
		windowProc: syscall.NewCallback(tray.windowProc),
		instance:   instance,
		className:  syscall.StringToUTF16Ptr("Pocket32BridgeTrayWindow"),
	}
	atom, _, err := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		return nil, nil, fmt.Errorf("RegisterClassW: %w", err)
	}
	unregister := func() { user.NewProc("UnregisterClassW").Call(atom, instance) }
	// A hidden top-level window receives Explorer's TaskbarCreated broadcast.
	// A message-only window would miss it.
	hwnd, _, err := user.NewProc("CreateWindowExW").Call(0, atom, 0, 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		unregister()
		return nil, nil, fmt.Errorf("CreateWindowExW: %w", err)
	}
	tray.hwnd = hwnd
	return tray, func() {
		if !tray.destroyed {
			user.NewProc("DestroyWindow").Call(hwnd)
		}
		unregister()
	}, nil
}

func (tray *winTray) messageLoop(ctx context.Context) error {
	stop, stopped := make(chan struct{}), make(chan struct{})
	post := tray.user.NewProc("PostMessageW")
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			posted, _, err := post.Call(tray.hwnd, wmClose, 0, 0)
			if posted == 0 {
				log.Printf("close tray window: %v", err)
			}
		case <-stop:
		}
	}()
	tray.running = true
	defer func() {
		tray.running = false
		close(stop)
		<-stopped
	}()
	get := tray.user.NewProc("GetMessageW")
	translate := tray.user.NewProc("TranslateMessage")
	dispatch := tray.user.NewProc("DispatchMessageW")
	var message winMessage
	for {
		result, _, err := get.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case -1:
			return fmt.Errorf("GetMessageW: %w", err)
		case 0:
			return nil
		}
		translate.Call(uintptr(unsafe.Pointer(&message)))
		dispatch.Call(uintptr(unsafe.Pointer(&message)))
	}
}

func (tray *winTray) windowProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wmDestroy:
		tray.removeIcon()
		tray.destroyed = true
		if tray.running {
			tray.user.NewProc("PostQuitMessage").Call(0)
		}
		return 0
	case wmEndSession:
		if wParam != 0 {
			tray.user.NewProc("DestroyWindow").Call(hwnd)
		}
		return 0
	case tray.taskbarReady:
		if tray.icon.hwnd != 0 {
			// Windows also broadcasts on primary display DPI changes.
			tray.removeIcon()
			if err := tray.addIcon(); err != nil {
				log.Printf("restore tray icon: %v", err)
			}
		}
		return 0
	case wmTrayIcon:
		if tray.menu != 0 && !tray.busy && uint16(lParam>>16) == trayIconID {
			switch uint16(lParam) {
			case wmContextMenu, ninSelect, ninKeySelect:
				tray.showMenu()
			}
		}
		return 0
	}
	result, _, _ := tray.defWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}

func (tray *winTray) addInitialIcon(ctx context.Context) error {
	// A sign-in shortcut can run while Explorer is still starting.
	deadline := time.NewTimer(4 * time.Second)
	defer deadline.Stop()
	retry := time.NewTicker(250 * time.Millisecond)
	defer retry.Stop()
	for {
		err := tray.addIcon()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-deadline.C:
			return err
		case <-retry.C:
		}
	}
}

func (tray *winTray) addIcon() error {
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	icon, _, err := tray.user.NewProc("LoadIconW").Call(instance, 1)
	if icon == 0 {
		icon, _, err = tray.user.NewProc("LoadIconW").Call(0, idiApplication)
	}
	if icon == 0 {
		return fmt.Errorf("LoadIconW: %w", err)
	}
	tray.icon = winNotificationIcon{
		size:     uint32(unsafe.Sizeof(winNotificationIcon{})),
		hwnd:     tray.hwnd,
		id:       trayIconID,
		flags:    nifMessage | nifIcon | nifTip | nifShowTip,
		callback: wmTrayIcon,
		icon:     icon,
		version:  notifyVersion4,
	}
	copy(tray.icon.tip[:], syscall.StringToUTF16("Pocket32 Bridge ("+tray.info.mode+")"))
	if !tray.notify(nimAdd) {
		return errors.New("could not add a notification-area icon; run --tray from an interactive Windows desktop")
	}
	tray.iconAdded = true
	if !tray.notify(nimSetVersion) {
		tray.removeIcon()
		return errors.New("could not enable Windows notification-area icon version 4")
	}
	return nil
}

func (tray *winTray) removeIcon() {
	if tray.iconAdded {
		tray.notify(nimDelete)
		tray.iconAdded = false
	}
}

func (tray *winTray) notify(operation uintptr) bool {
	result, _, _ := tray.shell.NewProc("Shell_NotifyIconW").Call(operation, uintptr(unsafe.Pointer(&tray.icon)))
	return result != 0
}

func (tray *winTray) createMenu() error {
	menu, _, err := tray.user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return fmt.Errorf("CreatePopupMenu: %w", err)
	}
	appendItem := tray.user.NewProc("AppendMenuW")
	for _, item := range []struct {
		id    uintptr
		label string
	}{
		{trayOpenStudio, language.T("Открыть Pocket Studio")},
		{trayOpenSim, language.T("Открыть Pocket Simulator")},
		{trayShowPairing, language.T("Новые коды сопряжения")},
		{trayDevicePair, language.T("Сопряжение устройства по LAN")},
		{trayDeviceRevoke, language.T("Отозвать устройство по LAN")},
		{trayExit, language.T("Завершить Pocket32 Bridge")},
	} {
		if tray.info.device == nil && (item.id == trayDevicePair || item.id == trayDeviceRevoke) {
			continue
		}
		label := syscall.StringToUTF16Ptr(item.label)
		if ok, _, err := appendItem.Call(menu, 0, item.id, uintptr(unsafe.Pointer(label))); ok == 0 {
			tray.user.NewProc("DestroyMenu").Call(menu)
			return fmt.Errorf("AppendMenuW: %w", err)
		}
	}
	tray.menu = menu
	return nil
}

func (tray *winTray) showMenu() {
	tray.busy = true
	defer func() { tray.busy = false }()
	position := tray.menuAnchor()
	tray.user.NewProc("SetForegroundWindow").Call(tray.hwnd)
	command, _, _ := tray.user.NewProc("TrackPopupMenu").Call(tray.menu, tpmRightButton|tpmNoNotify|tpmReturnCmd,
		uintptr(position.x), uintptr(position.y), 0, tray.hwnd, 0)
	if tray.destroyed {
		return
	}
	// The benign posted message lets subsequent tray menus retain focus.
	tray.user.NewProc("PostMessageW").Call(tray.hwnd, wmNull, 0, 0)
	switch command {
	case trayOpenStudio:
		tray.openPage("/studio")
	case trayOpenSim:
		tray.openPage("/simulator")
	case trayShowPairing:
		codes, err := tray.info.renewCodes()
		if err != nil {
			tray.dialog("Pocket32 Bridge", language.T("Не удалось создать коды сопряжения."), mbIconError)
			return
		}
		message := fmt.Sprintf(language.T("Код Pocket Studio: %s\r\nКод симулятора или устройства: %s\r\n\r\nКоды одноразовые и действуют 10 минут. Сопряжение новой вкладки завершит прежнюю сессию той же роли."), codes.Studio, codes.Device)
		tray.dialog(language.T("Коды сопряжения Pocket32"), message, mbIconInfo)
	case trayDevicePair:
		device := tray.info.activeDevice()
		if device == nil {
			tray.dialog("Pocket32 Bridge", language.T("LAN-вход устройства пока недоступен."), mbIconInfo)
			return
		}
		code, err := device.endpoint.RenewCode()
		if err != nil {
			tray.dialog("Pocket32 Bridge", language.T("Не удалось создать код сопряжения устройства."), mbIconError)
			return
		}
		message := fmt.Sprintf(language.T("%s\r\nКод устройства %s\r\n\r\nКод одноразовый и действует 10 минут."), device.url(), code)
		tray.dialog(language.T("Сопряжение по LAN"), message, mbIconInfo)
	case trayDeviceRevoke:
		device := tray.info.activeDevice()
		if device == nil {
			tray.dialog("Pocket32 Bridge", language.T("LAN-вход устройства пока недоступен."), mbIconInfo)
			return
		}
		if err := device.endpoint.Revoke(); err != nil {
			tray.dialog("Pocket32 Bridge", language.T("Не удалось сохранить отзыв доступа."), mbIconError)
			return
		}
		tray.dialog("Pocket32 Bridge", language.T("Доступ сетевого устройства отозван."), mbIconInfo)
	case trayExit:
		tray.user.NewProc("DestroyWindow").Call(tray.hwnd)
		return
	}
	if tray.iconAdded {
		tray.notify(nimSetFocus)
	}
}

func (tray *winTray) menuAnchor() winPoint {
	id := winNotificationIconID{size: uint32(unsafe.Sizeof(winNotificationIconID{})), hwnd: tray.hwnd, id: trayIconID}
	var bounds struct{ left, top, right, bottom int32 }
	result, _, _ := tray.shell.NewProc("Shell_NotifyIconGetRect").Call(uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&bounds)))
	if int32(result) == 0 {
		return winPoint{x: bounds.left, y: bounds.top}
	}
	var cursor winPoint
	tray.user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&cursor)))
	return cursor
}

func (tray *winTray) openPage(route string) {
	var err error
	if route == "/studio" {
		err = tray.info.launch()
	} else {
		err = openBrowser(tray.info.pageURL(route))
	}
	if err != nil {
		tray.dialog("Pocket32 Bridge", language.T("Не удалось открыть окно.\r\n\r\n")+err.Error(), mbIconError)
	}
}

func (tray *winTray) dialog(title, message string, flags uintptr) {
	text := syscall.StringToUTF16Ptr(message)
	caption := syscall.StringToUTF16Ptr(title)
	if ok, _, err := tray.user.NewProc("MessageBoxW").Call(tray.hwnd, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(caption)), flags); ok == 0 {
		log.Printf("show tray dialog: %v", err)
	}
}

func detachPrivateConsole() {
	var process uint32
	count, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&process)), 1)
	if count == 1 && process == uint32(syscall.Getpid()) {
		// Preserve a shared console and release the one opened solely for this process.
		kernel32.NewProc("FreeConsole").Call()
	}
}
