package bridge

import (
	"errors"
	"reflect"
	"testing"
)

func TestShortcutSendsChordAndRecoversPartialInput(t *testing.T) {
	chord := []string{"ArrowLeft", "ArrowRight"}
	want := []shortcutEvent{
		{code: 0x25, extended: true},
		{code: 0x27, extended: true},
		{code: 0x27, extended: true, release: true},
		{code: 0x25, extended: true, release: true},
	}
	for _, accepted := range []int{0, 1, 2, 3, 4} {
		var batches [][]shortcutEvent
		err := sendShortcut(chord, func(uint16) bool { return false }, func(events []shortcutEvent) int {
			batches = append(batches, append([]shortcutEvent(nil), events...))
			if len(batches) == 1 {
				return accepted
			}
			return len(events)
		})
		if (err == nil) != (accepted == len(want)) || !reflect.DeepEqual(batches[0], want) {
			t.Fatalf("%d accepted: batches=%+v err=%v", accepted, batches, err)
		}
		cleanup := map[int][]shortcutEvent{1: want[3:], 2: want[2:], 3: want[3:]}[accepted]
		if len(cleanup) > 0 {
			if len(batches) != 2 || !reflect.DeepEqual(batches[1], cleanup) {
				t.Fatalf("%d accepted: expected cleanup %+v, got %+v", accepted, cleanup, batches)
			}
		} else if len(batches) != 1 {
			t.Fatalf("%d accepted: unexpected extra writes %+v", accepted, batches)
		}
	}
}

func TestShortcutRejectsUnknownRepeatedAndPhysicallyHeldKeys(t *testing.T) {
	for _, names := range [][]string{{}, {"ArrowLeft", "ArrowLeft"}, {"F25"}, {"VK_PACKET"}} {
		err := sendShortcut(names, func(uint16) bool { return false }, func([]shortcutEvent) int {
			t.Fatalf("sent invalid chord %v", names)
			return 0
		})
		if err == nil {
			t.Fatalf("accepted invalid chord %v", names)
		}
	}
	err := sendShortcut([]string{"Control", "KeyM"}, func(code uint16) bool { return code == 0x11 }, func([]shortcutEvent) int {
		t.Fatal("replaced physically held key state")
		return 0
	})
	if !errors.Is(err, errShortcutHeld) {
		t.Fatalf("held chord: %v", err)
	}
}
