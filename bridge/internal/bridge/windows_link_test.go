package bridge

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestWindowsLinkCatalogAcceptsOnlyAnExplicitLocalShortcut(t *testing.T) {
	data, err := os.ReadFile("../../../protocol/testdata/windows-link-actions.json")
	if err != nil {
		t.Fatal(err)
	}
	items, err := parseWindowsActions(data)
	if err != nil || len(items) != 2 || !macroLeafKind(items[0].Kind) {
		t.Fatalf("expected an explicit shortcut and a macro, got %+v (%v)", items, err)
	}
	for name, attrs := range map[string]string{
		"exe":         `"path":"C:\\notes.exe"`,
		"url file":    `"path":"C:\\notes.url"`,
		"network":     `"path":"\\\\server\\share\\notes.lnk"`,
		"stream":      `"path":"C:\\notes.lnk:other"`,
		"url target":  `"url":"https://example.com"`,
		"arguments":   `"path":"C:\\notes.lnk","args":[]`,
		"verb":        `"path":"C:\\notes.lnk","command":"runas"`,
		"inline hash": `"path":"C:\\notes.lnk","linkDigest":"not approved"`,
	} {
		t.Run(name, func(t *testing.T) {
			catalog := `{"actions":[{"id":"link.test","label":"Test","kind":"link",` + attrs + `}]}`
			if _, err := parseWindowsActions([]byte(catalog)); err == nil {
				t.Fatal("accepted an invalid link action")
			}
		})
	}
}

func TestWindowsLinkDigestRejectsWrongFormatAndLimitsInput(t *testing.T) {
	data := windowsLinkHeaderFixture()
	before, err := windowsLinkDigest(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	data[30] = 1
	after, err := windowsLinkDigest(bytes.NewReader(data))
	if err != nil || before == after {
		t.Fatalf("changing the shortcut must change its digest (%v)", err)
	}
	data[4] ^= 0xff
	if _, err := windowsLinkDigest(bytes.NewReader(data)); err == nil {
		t.Fatal("accepted the wrong Shell Link CLSID")
	}
	if _, err := windowsLinkDigest(bytes.NewReader(windowsLinkHeaderFixture()[:20])); err == nil {
		t.Fatal("accepted a truncated header")
	}
	oversized := append(windowsLinkHeaderFixture(), strings.Repeat("x", maxWindowsLinkBytes)...)
	if _, err := windowsLinkDigest(bytes.NewReader(oversized)); err == nil {
		t.Fatal("accepted an oversized shortcut")
	}
}

func windowsLinkHeaderFixture() []byte {
	data := make([]byte, 80)
	copy(data, []byte{0x4c, 0, 0, 0, 0x01, 0x14, 0x02, 0, 0, 0, 0, 0, 0xc0, 0, 0, 0, 0, 0, 0, 0x46})
	return data
}
