package protocol

import (
	"os"
	"testing"
)

func TestEinkSettings(t *testing.T) {
	raw, err := os.ReadFile("testdata/eink-monitor.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Decode[EinkSettings](raw)
	if err != nil || cfg != (EinkSettings{2, 300, 2000}) || !cfg.Valid() {
		t.Fatal("monitor fixture", err)
	}
	for _, test := range []struct {
		cfg   EinkSettings
		valid bool
	}{
		{EinkSettings{0, 12, 0}, true}, {EinkSettings{1, 60, 1000}, true}, {EinkSettings{3, 12, 60000}, true},
		{EinkSettings{3, 300, 1000}, true}, {EinkSettings{3, 11, 0}, false}, {EinkSettings{0, 60, 0}, false},
		{EinkSettings{4, 60, 0}, false}, {EinkSettings{2, 300, 999}, false}, {EinkSettings{3, 300, 60001}, false},
	} {
		if test.cfg.Valid() != test.valid {
			t.Errorf("unexpected validity: %+v", test.cfg)
		}
	}
}
