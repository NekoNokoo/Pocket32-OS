package protocol

import (
	"os"
	"testing"
)

func TestPowerSettings(t *testing.T) {
	raw, err := os.ReadFile("testdata/power.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Decode[PowerSettings](raw)
	if err != nil || cfg != (PowerSettings{5, true, true, true}) {
		t.Fatal(cfg, err)
	}
	for _, minutes := range []uint32{0, 1, 5, 17, 1440, 1441, 0xffffffff} {
		cfg.Minutes = minutes
		if cfg.Valid() != (minutes <= 1440) {
			t.Fatal(minutes)
		}
	}
	for _, raw := range []string{
		`{"minutes":5}`,
		`{"minutes":-1,"keepOnline":true,"keepCharging":false,"afterDisconnect":true}`,
		`{"minutes":1,"keepOnline":1,"keepCharging":false,"afterDisconnect":true}`,
		`{"minutes":1,"keepOnline":true,"keepCharging":false,"afterDisconnect":true,"extra":false}`,
	} {
		if _, err := Decode[PowerSettings]([]byte(raw)); err == nil {
			t.Fatal("accepted", raw)
		}
	}
}
