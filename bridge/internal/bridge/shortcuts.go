package bridge

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

const maxShortcutKeys = 4

type shortcutEvent struct {
	code     uint16
	extended bool
	release  bool
}

var shortcutKeys = func() map[string]shortcutEvent {
	keys := map[string]shortcutEvent{
		"Control": {code: 0x11}, "Shift": {code: 0x10}, "Alt": {code: 0x12},
		"Backspace": {code: 0x08}, "Tab": {code: 0x09}, "Enter": {code: 0x0D},
		"Escape": {code: 0x1B}, "Space": {code: 0x20},
		"PageUp": {code: 0x21, extended: true}, "PageDown": {code: 0x22, extended: true},
		"End": {code: 0x23, extended: true}, "Home": {code: 0x24, extended: true},
		"ArrowLeft": {code: 0x25, extended: true}, "ArrowUp": {code: 0x26, extended: true},
		"ArrowRight": {code: 0x27, extended: true}, "ArrowDown": {code: 0x28, extended: true},
		"Insert": {code: 0x2D, extended: true}, "Delete": {code: 0x2E, extended: true},
	}
	for key := 'A'; key <= 'Z'; key++ {
		keys["Key"+string(key)] = shortcutEvent{code: uint16(key)}
	}
	for key := '0'; key <= '9'; key++ {
		keys["Digit"+string(key)] = shortcutEvent{code: uint16(key)}
	}
	for key := 1; key <= 24; key++ {
		keys["F"+strconv.Itoa(key)] = shortcutEvent{code: uint16(0x6F + key)}
	}
	return keys
}()

var errShortcutHeld = errors.New("shortcut key already held")

func shortcutKeyNames() []string { return slices.Sorted(maps.Keys(shortcutKeys)) }

func shortcutEvents(names []string) ([]shortcutEvent, error) {
	if len(names) == 0 || len(names) > maxShortcutKeys {
		return nil, errors.New("select one to four keys")
	}
	pressed := make([]shortcutEvent, 0, len(names))
	seen := map[uint16]bool{}
	for _, name := range names {
		event, known := shortcutKeys[name]
		if !known || seen[event.code] {
			return nil, errors.New("select distinct supported keys")
		}
		seen[event.code] = true
		pressed = append(pressed, event)
	}
	// Modifier presses must precede the keys they modify.
	isModifier := func(event shortcutEvent) int {
		if event.code >= 0x10 && event.code <= 0x12 {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(pressed, func(a, b shortcutEvent) int { return isModifier(a) - isModifier(b) })

	events := make([]shortcutEvent, 0, 2*len(pressed))
	events = append(events, pressed...)
	for index := len(pressed) - 1; index >= 0; index-- {
		release := pressed[index]
		release.release = true
		events = append(events, release)
	}
	return events, nil
}

func sendShortcut(names []string, held func(uint16) bool, send func([]shortcutEvent) int) error {
	events, err := shortcutEvents(names)
	if err != nil {
		return err
	}
	keys := len(events) / 2
	for _, event := range events[:keys] {
		if held(event.code) {
			return errShortcutHeld
		}
	}
	sent := send(events)
	if sent == len(events) {
		return nil
	}
	if sent > 0 && sent < len(events) {
		// Windows accepts a prefix. Send only missing releases for accepted presses.
		missing := events[max(sent, len(events)-sent):]
		for len(missing) > 0 {
			n := send(missing)
			if n <= 0 || n >= len(missing) {
				break
			}
			missing = missing[n:]
		}
	}
	return fmt.Errorf("Windows accepted %d of %d shortcut input events", sent, len(events))
}
