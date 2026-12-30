package protocol

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

func imageProfileFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/image-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestImageProfileRoundTrip(t *testing.T) {
	fixture := imageProfileFixture(t)
	p, err := Decode[Profile](fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(p); err != nil {
		t.Fatal(err)
	}
	if p.HasAction("demo.ping") {
		t.Fatal("image target authorized an action")
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var original, roundTrip any
	if err := json.Unmarshal(fixture, &original); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(original, roundTrip) {
		t.Fatalf("image profile changed on round trip: %s", data)
	}
}

func TestInvalidImageProfile(t *testing.T) {
	cases := map[string]struct {
		old, replacement string
	}{
		"missing asset reference": {"demo.ping\" }", "missing\" }"},
		"missing image target":    {", \"target\": \"demo.ping\"", ""},
		"metric source":           {"\"target\":", "\"source\": \"cpu.percent\", \"target\":"},
		"invalid asset ID":        {"\"assets\": {", "\"assets\": {\"bad/id\": {\"name\": \"Extra\", \"width\": 1, \"height\": 1, \"bits\": \"AA==\"},"},
		"missing name":            {"\"name\": \"Monochrome pattern\", ", ""},
		"blank name":              {"Monochrome pattern", "\\u2002 "},
		"control in name":         {"Monochrome pattern", "Monochrome\\u007f"},
		"long name":               {"Monochrome pattern", strings.Repeat("界", 81)},
		"zero width":              {"\"width\": 9", "\"width\": 0"},
		"oversize width":          {"\"width\": 9", "\"width\": 801"},
		"oversize height":         {"\"height\": 2", "\"height\": 801"},
		"fractional dimension":    {"\"width\": 9", "\"width\": 9.5"},
		"pixel count":             {"\"width\": 9, \"height\": 2", "\"width\": 800, \"height\": 481"},
		"packed length":           {"gID/AA==", "gID/AAA="},
		"line padding":            {"gID/AA==", "gID/AQ=="},
		"base64 padding":          {"gID/AA==", "gID/AA"},
		"base64 alphabet":         {"gID/AA==", "gID_AA=="},
		"base64 unused bits":      {"gID/AA==", "gID/AB=="},
		"base64 line break":       {"gID/AA==", "gID/AA==\\n"},
	}
	fixture := string(imageProfileFixture(t))
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			data := strings.Replace(fixture, tc.old, tc.replacement, 1)
			if data == fixture {
				t.Fatal("test did not change the fixture")
			}
			p, err := Decode[Profile]([]byte(data))
			if err == nil && Validate(p) == nil {
				t.Fatal("accepted invalid image profile")
			}
		})
	}
}

func TestImageProfilePackedBudget(t *testing.T) {
	fixture := string(imageProfileFixture(t))
	valid := strings.NewReplacer(
		"\"width\": 9, \"height\": 2", "\"width\": 800, \"height\": 480",
		"gID/AA==", base64.StdEncoding.EncodeToString(make([]byte, 48000)),
	).Replace(fixture)
	withExtra := strings.Replace(valid, "\"assets\": {", "\"assets\": {\n"+
		"\"extra\": { \"name\": \"Extra\", \"width\": 1, \"height\": 1, \"bits\": \"AA==\" },", 1)
	t.Run("exact packed budget", func(t *testing.T) {
		p, err := Decode[Profile]([]byte(valid))
		if err != nil {
			t.Fatal(err)
		}
		if err := Validate(p); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("one packed byte too many", func(t *testing.T) {
		p, err := Decode[Profile]([]byte(withExtra))
		if err != nil {
			t.Fatal(err)
		}
		if Validate(p) == nil {
			t.Fatal("accepted a profile over the total packed-byte budget")
		}
	})
}

func TestImageProfileAssetCount(t *testing.T) {
	fixture := string(imageProfileFixture(t))
	for _, count := range []int{8, 9} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			var assets strings.Builder
			assets.WriteString("\"assets\": {\n")
			for i := 1; i < count; i++ {
				fmt.Fprintf(&assets, "\"extra-%d\": { \"name\": \"Extra\", \"width\": 1, \"height\": 1, \"bits\": \"AA==\" },", i)
			}
			data := strings.Replace(fixture, "\"assets\": {", assets.String(), 1)
			p, err := Decode[Profile]([]byte(data))
			if err != nil {
				t.Fatal(err)
			}
			if err := Validate(p); (err == nil) != (count == 8) {
				t.Fatalf("validation for %d assets returned %v", count, err)
			}
		})
	}
}
