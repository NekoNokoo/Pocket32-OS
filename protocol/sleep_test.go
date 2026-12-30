package protocol

import (
	"os"
	"strings"
	"testing"
)

func TestSleepRaster(t *testing.T) {
	raw, err := os.ReadFile("testdata/sleep-reset.json")
	if err != nil {
		t.Fatal(err)
	}
	reset, err := Decode[SleepSet](raw)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile("testdata/sleep-image-reset.json")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := Decode[SleepImage](raw)
	if err != nil {
		t.Fatal(err)
	}
	if image, err := reset.Image(); err != nil || image != expected || image.Bits != "" || image.CRC != 0 {
		t.Fatal("unexpected reset image")
	}
	for _, bad := range []string{"AA==", strings.Repeat("A", 63999) + "=", strings.Repeat("A", 64000) + "\n"} {
		if _, err := (SleepSet{Bits: bad}).Image(); err == nil {
			t.Fatal("invalid raster accepted")
		}
	}
	image, err := (SleepSet{Bits: strings.Repeat("/", 64000)}).Image()
	if err != nil || image.CRC != 3826628422 {
		t.Fatalf("invalid CRC: %d %v", image.CRC, err)
	}
}
