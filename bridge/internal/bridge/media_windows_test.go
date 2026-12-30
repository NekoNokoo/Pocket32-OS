package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestNativeWindowsMediaDispatchUsesAllowlistedVirtualKeys(t *testing.T) {
	for command, key := range map[string]uint16{
		"play_pause": 0xB3, "next": 0xB0, "previous": 0xB1, "stop": 0xB2,
		"volume_up": 0xAF, "volume_down": 0xAE, "mute": 0xAD,
	} {
		t.Run(command, func(t *testing.T) {
			host := nativeWindowsMediaHost(t, command)
			public, err := json.Marshal(host.Catalog())
			if err != nil || string(public) != `[{"id":"player.control","label":"Player control","kind":"media"}]` {
				t.Fatalf("unexpected public media catalog: %s, %v", public, err)
			}
			calls := 0
			host.sendMediaInput = func(inputs []windowsInput) uint32 {
				calls++
				if len(inputs) != 2 {
					t.Fatalf("expected two keyboard events, got %+v", inputs)
				}
				for i, flags := range []uint32{0, 2} {
					event := inputs[i]
					if event.kind != 1 || event.keyboard != (windowsKeyboardInput{virtualKey: key, flags: flags}) {
						t.Fatalf("incorrect event %d for %s: %+v", i, command, event)
					}
				}
				return 2
			}
			if _, err := host.Execute(command); err == nil || calls != 0 {
				t.Fatalf("execution accepted a direct command: %v", err)
			}
			result, err := host.Execute("player.control")
			if err != nil || result.ID != "player.control" || result.Message == "" || calls != 1 {
				t.Fatalf("unexpected result %+v, calls %d, error %v", result, calls, err)
			}
		})
	}
}

func TestNativeWindowsMediaDispatchReportsPartialAcceptance(t *testing.T) {
	host := nativeWindowsMediaHost(t, "volume_up")
	for _, accepted := range []uint32{0, 1} {
		t.Run(fmt.Sprint(accepted), func(t *testing.T) {
			calls := 0
			host.sendMediaInput = func(inputs []windowsInput) uint32 {
				calls++
				if calls == 1 {
					return accepted
				}
				if len(inputs) != 1 || inputs[0].keyboard.virtualKey != 0xAF || inputs[0].keyboard.flags != 2 {
					t.Fatalf("partial dispatch must recover with only the key-up event: %+v", inputs)
				}
				return 1
			}
			result, err := host.Execute("player.control")
			if result != (ActionResult{}) || err == nil || calls != 1+int(accepted) {
				t.Fatalf("unexpected result %+v, calls %d, error %v", result, calls, err)
			}
		})
	}
}

func TestWindowsMediaInputLayoutMatchesWin32ABI(t *testing.T) {
	var input windowsInput
	wantSize, wantOffset := uintptr(40), uintptr(8)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		wantSize, wantOffset = 28, 4
	}
	if got := unsafe.Sizeof(input); got != wantSize {
		t.Fatalf("INPUT size is %d, want %d", got, wantSize)
	}
	if got := unsafe.Offsetof(input.keyboard); got != wantOffset {
		t.Fatalf("INPUT union offset is %d, want %d", got, wantOffset)
	}
	if got := unsafe.Offsetof(input.keyboard.flags); got != 4 {
		t.Fatalf("KEYBDINPUT flags offset is %d, want 4", got)
	}
	if got := unsafe.Offsetof(input.keyboard.extraInfo); got != (2 * wantOffset) {
		t.Fatalf("KEYBDINPUT extra info offset is %d, want %d", got, 2*wantOffset)
	}
}

func nativeWindowsMediaHost(t *testing.T, command string) *windowsHost {
	t.Helper()
	catalog := filepath.Join(t.TempDir(), "actions.json")
	data := fmt.Sprintf(`{"actions":[{"id":"player.control","label":"Player control","kind":"media","command":%q}]}`, command)
	if err := os.WriteFile(catalog, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	return host.(*windowsHost)
}

func TestWindowsShortcutDispatchConvertsWin32Flags(t *testing.T) {
	host := nativeWindowsMediaHost(t, "play_pause")
	host.shortcutKeyHeld = func(uint16) bool { return false }
	calls := 0
	host.sendMediaInput = func(events []windowsInput) uint32 {
		calls++
		want := []windowsKeyboardInput{
			{virtualKey: 0x11},
			{virtualKey: 0x25, flags: 1},
			{virtualKey: 0x25, flags: 3},
			{virtualKey: 0x11, flags: 2},
		}
		if len(events) != len(want) {
			t.Fatalf("received %d events, want %d", len(events), len(want))
		}
		for i, event := range events {
			if event.kind != 1 || event.keyboard != want[i] {
				t.Fatalf("event %d: %+v, want %+v", i, event, want[i])
			}
		}
		return uint32(len(events))
	}
	if err := host.SendShortcut([]string{"ArrowLeft", "Control"}); err != nil || calls != 1 {
		t.Fatalf("calls=%d, error=%v", calls, err)
	}
}
