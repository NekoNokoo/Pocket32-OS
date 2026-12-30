package protocol

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestDefaultProfileIsValid(t *testing.T) {
	if err := Validate(DefaultProfile()); err != nil {
		t.Fatal(err)
	}
}

func TestProfileValidation(t *testing.T) {
	for name, mutate := range map[string]func(*Profile){
		"version":                   func(p *Profile) { p.Version = 4 },
		"outside canvas":            func(p *Profile) { p.Pages[0].Widgets[0].X = 479 },
		"unknown metric":            func(p *Profile) { p.Pages[0].Widgets[1].Source = "cpu.fake" },
		"missing navigation target": func(p *Profile) { p.Pages[0].Widgets[0].Kind = "page"; p.Pages[0].Widgets[0].Target = "missing" },
		"duplicate widget":          func(p *Profile) { p.Pages[0].Widgets = append(p.Pages[0].Widgets, p.Pages[0].Widgets[0]) },
		"invalid button gesture":    func(p *Profile) { p.Buttons["left.triple"] = Binding{Kind: "next"} },
	} {
		t.Run(name, func(t *testing.T) {
			p := DefaultProfile()
			mutate(&p)
			if Validate(p) == nil {
				t.Fatal("accepted invalid profile")
			}
		})
	}
}

func TestWidgetFontProfile(t *testing.T) {
	raw, err := os.ReadFile("testdata/widget-font-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Decode[Profile](raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(p); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		strings.Replace(string(raw), `"version": 2`, `"version": 1`, 1),
		strings.Replace(string(raw), `"fontSize": 24`, `"fontSize": 9`, 1),
		strings.Replace(string(raw), `"fontSize": 24`, `"fontSize": 65`, 1),
		strings.Replace(string(raw), `"fontSize": 24`, `"fontSize": null`, 1),
		strings.Replace(string(raw), `"kind": "text"`, `"kind": "separator"`, 1),
	} {
		if candidate, err := Decode[Profile]([]byte(invalid)); err == nil && Validate(candidate) == nil {
			t.Fatalf("accepted invalid font profile: %s", invalid)
		}
	}
}

func TestDecodeRequiresSingleValueAndKnownFields(t *testing.T) {
	for _, raw := range []json.RawMessage{
		[]byte(`{"id":"demo","command":"no"}`),
		[]byte(`{"id":"demo"} {"id":"extra"}`),
		[]byte(`{"id":"a","id":"b"}`),
		[]byte(`{"ID":"demo"}`),
		[]byte(`null`),
		[]byte(`{}`),
	} {
		if _, err := Decode[struct {
			ID string `json:"id"`
		}](raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
