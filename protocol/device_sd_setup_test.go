package protocol

import (
	"os"
	"strings"
	"testing"
)

func TestDeviceSDSetupContract(t *testing.T) {
	fixture, err := os.ReadFile("testdata/device-sd-setup.json")
	if err != nil {
		t.Fatal(err)
	}
	setup, err := ParseDeviceSDSetup(fixture)
	if err != nil || setup.Version != 1 || setup.Host != "192.0.2.20" || setup.Port != 47323 {
		t.Fatalf("unexpected setup: %+v (%v)", setup, err)
	}
	for _, data := range []string{
		strings.Replace(string(fixture), `"v":1`, `"v":1,"password":"redacted"`, 1),
		strings.Replace(string(fixture), `"v":1`, `"v":2`, 1),
		strings.Replace(string(fixture), `47323`, `0`, 1),
		strings.Replace(string(fixture), `192.0.2.20`, `224.0.0.1`, 1),
		strings.Replace(string(fixture), `0123456789abcdef`, `!123456789abcdef`, 1),
		string(fixture) + strings.Repeat(" ", MaxDeviceSDSetupBytes),
	} {
		if _, err := ParseDeviceSDSetup([]byte(data)); err == nil {
			t.Fatal("accepted invalid microSD setup")
		}
	}
}
