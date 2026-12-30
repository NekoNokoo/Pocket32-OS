package protocol

import (
	"os"
	"strings"
	"testing"
)

func TestShortcutActionIconProfile(t *testing.T) {
	fixture, err := os.ReadFile("testdata/shortcut-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := Decode[Profile](fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(profile); err != nil || !profile.HasAction("shortcut.arrows") {
		t.Fatalf("invalid shortcut profile: %v", err)
	}
	for _, invalid := range []string{
		strings.Replace(string(fixture), `"icon": "arrows"`, `"icon": "missing"`, 1),
		strings.Replace(string(fixture), `"icon": "arrows"`, `"icon": ""`, 1),
		strings.Replace(string(fixture), `"label": "", "icon": "arrows"`, `"label": ""`, 1),
		strings.Replace(string(fixture), `"kind": "action", "label": "", "icon": "arrows", "target": "shortcut.arrows"`,
			`"kind": "text", "label": "Текст", "icon": "arrows"`, 1),
	} {
		broken, err := Decode[Profile]([]byte(invalid))
		if err == nil && Validate(broken) == nil {
			t.Fatalf("accepted invalid profile: %s", invalid)
		}
	}
}
