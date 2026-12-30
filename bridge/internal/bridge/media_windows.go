package bridge

import (
	"errors"
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"
)

type windowsKeyboardInput struct {
	virtualKey uint16
	scanCode   uint16
	flags      uint32
	time       uint32
	extraInfo  uintptr
}

type windowsInput struct {
	kind     uint32
	keyboard windowsKeyboardInput
	// The INPUT union is sized for MOUSEINPUT, eight bytes larger than
	// KEYBDINPUT on both 32- and 64-bit Windows.
	_ [8]byte
}

func loadWindowsMediaSender() (func([]windowsInput) uint32, error) {
	dir, err := windowsSystemDirectory()
	if err != nil {
		return nil, err
	}
	sendInput := syscall.NewLazyDLL(filepath.Join(dir, "user32.dll")).NewProc("SendInput")
	if err := sendInput.Find(); err != nil {
		return nil, err
	}
	return func(inputs []windowsInput) uint32 {
		sent, _, _ := sendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
		return uint32(sent)
	}, nil
}

func dispatchWindowsMedia(command string, send func([]windowsInput) uint32) error {
	key := windowsMediaVirtualKey(command)
	if key == 0 {
		return errors.New("unsupported media command")
	}
	const inputKeyboard = 1
	const keyUp = 2
	inputs := [...]windowsInput{
		{kind: inputKeyboard, keyboard: windowsKeyboardInput{virtualKey: key}},
		{kind: inputKeyboard, keyboard: windowsKeyboardInput{virtualKey: key, flags: keyUp}},
	}
	sent := send(inputs[:])
	if sent == uint32(len(inputs)) {
		return nil
	}
	if sent == 1 {
		// Release the key without repeating a potentially accepted press.
		send(inputs[1:])
	}
	return fmt.Errorf("Windows accepted %d of %d media input events", sent, len(inputs))
}

func loadWindowsShortcutState() (func(uint16) bool, error) {
	dir, err := windowsSystemDirectory()
	if err != nil {
		return nil, err
	}
	state := syscall.NewLazyDLL(filepath.Join(dir, "user32.dll")).NewProc("GetAsyncKeyState")
	if err := state.Find(); err != nil {
		return nil, err
	}
	return func(key uint16) bool {
		value, _, _ := state.Call(uintptr(key))
		return value&0x8000 != 0
	}, nil
}

func (h *windowsHost) SendShortcut(keys []string) error {
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	return sendShortcut(keys, h.shortcutKeyHeld, func(events []shortcutEvent) int {
		inputs := make([]windowsInput, len(events))
		for index, event := range events {
			inputs[index] = windowsInput{kind: 1, keyboard: windowsKeyboardInput{virtualKey: event.code}}
			if event.extended {
				inputs[index].keyboard.flags |= 1 // KEYEVENTF_EXTENDEDKEY
			}
			if event.release {
				inputs[index].keyboard.flags |= 2 // KEYEVENTF_KEYUP
			}
		}
		return int(h.sendMediaInput(inputs))
	})
}
