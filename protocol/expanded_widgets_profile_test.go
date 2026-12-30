package protocol

import (
	"os"
	"testing"
)

func TestExpandedWidgetsProfileFixtureIsValid(t *testing.T) {
	raw, err := os.ReadFile("testdata/expanded-widgets-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := Decode[Profile](raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(profile); err != nil {
		t.Fatal(err)
	}
}

func TestPassiveWidgetsDisallowSourceAndTarget(t *testing.T) {
	for _, kind := range []string{"text", "clock", "separator", "status"} {
		t.Run(kind, func(t *testing.T) {
			profile := DefaultProfile()
			widget := &profile.Pages[0].Widgets[0]
			widget.Kind, widget.Source, widget.Target = kind, "", ""
			if err := Validate(profile); err != nil {
				t.Fatalf("rejected empty source and target: %v", err)
			}
			widget.Source = "gpu.percent"
			if err := Validate(profile); err == nil {
				t.Fatal("accepted a nonempty source")
			}
			widget.Source, widget.Target = "", "overview"
			if err := Validate(profile); err == nil {
				t.Fatal("accepted a nonempty target")
			}
		})
	}
}

func TestPercentageWidgetsRequireKnownSourceAndEmptyTarget(t *testing.T) {
	for _, kind := range []string{"metric", "progress", "gauge"} {
		t.Run(kind, func(t *testing.T) {
			profile := DefaultProfile()
			widget := &profile.Pages[0].Widgets[0]
			widget.Kind, widget.Target = kind, ""
			for _, source := range []string{"cpu.percent", "ram.percent", "gpu.percent", "gpu.vram.percent", "system.battery.percent", "cpu.logical.0.0.percent", "cpu.logical.4999.23.percent"} {
				widget.Source = source
				if err := Validate(profile); err != nil {
					t.Errorf("rejected source %q: %v", source, err)
				}
			}
			for _, source := range []string{"", "gpu.fake", "cpu.logical.0.01.percent", "cpu.logical.0.10000.percent", "cpu.logical.-1.0.percent"} {
				widget.Source = source
				if err := Validate(profile); err == nil {
					t.Errorf("accepted source %q", source)
				}
			}
			widget.Source, widget.Target = "gpu.percent", "overview"
			if err := Validate(profile); err == nil {
				t.Fatal("accepted a nonempty target")
			}
		})
	}
}

func TestNonPercentageSourcesRequireNumericWidgets(t *testing.T) {
	profile := DefaultProfile()
	widget := &profile.Pages[0].Widgets[0]
	for _, source := range []string{"ram.total.gib", "ram.used.gib", "ram.available.gib", "disk.system.total.gib", "disk.system.free.gib",
		"disk.system.read.mibps", "disk.system.write.mibps", "network.recv.mibps", "network.send.mibps", "network.link",
		"system.uptime.min", "system.power.state", "cpu.frequency.mhz", "cpu.temperature.celsius", "cpu.package.watts",
		"gpu.radeon.temperature.celsius", "gpu.radeon.hotspot.celsius", "gpu.radeon.frequency.mhz", "gpu.radeon.package.watts", "gpu.radeon.fan.rpm",
		"disk.temperature.celsius", "disk.system.temperature.celsius"} {
		widget.Kind, widget.Source, widget.Target = "metric", source, ""
		if err := Validate(profile); err != nil {
			t.Errorf("rejected source %q: %v", source, err)
		}
		for _, kind := range []string{"progress", "gauge"} {
			widget.Kind = kind
			if err := Validate(profile); err == nil {
				t.Errorf("accepted source %q on %s", source, kind)
			}
		}
	}
}
