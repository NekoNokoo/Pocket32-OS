package bridge

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"
)

func TestMediaBuiltinsAreFinite(t *testing.T) {
	actions := map[string]windowsActionConfig{"media.next": {ID: "media.next", Kind: "application"}}
	catalog := installMediaActions(actions)
	if len(catalog) != 110 || actions["media.next"].Kind != "application" {
		t.Fatal("catalog collision")
	}
	for _, id := range []string{"media.volume.-1", "media.volume.101", "media.volume.1e2", "media.key"} {
		if _, ok := actions[id]; ok {
			t.Fatal(id)
		}
	}
	for _, id := range []string{"media.play", "media.pause", "media.volume.0", "media.volume.100", "media.forward", "media.backward"} {
		if actions[id].Kind != "media" {
			t.Fatal(id)
		}
	}
}
func TestMediaArtworkAndPeerCache(t *testing.T) {
	pic := image.NewGray(image.Rect(0, 0, 320, 240))
	for y := 0; y < 240; y++ {
		for x := 160; x < 320; x++ {
			pic.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, pic); err != nil {
		t.Fatal(err)
	}
	id, bits := mediaArtwork(raw.Bytes())
	b, err := base64.StdEncoding.DecodeString(bits)
	if err != nil || len(b) != 2048 || id == "" || b[0] != 255 || b[15] != 0 {
		t.Fatal("bitmap format")
	}
	session := &MediaSession{CoverID: id, Cover: bits}
	var one, two string
	if session.forPeer(&one).Cover == "" || session.forPeer(&one).Cover != "" || session.forPeer(&two).Cover == "" {
		t.Fatal("peer isolation")
	}
	(*MediaSession)(nil).forPeer(&one)
	if session.forPeer(&one).Cover == "" {
		t.Fatal("missing resend after idle")
	}
	if _, bad := mediaArtwork([]byte("X")); bad != "" {
		t.Fatal("invalid image accepted")
	}
}
func TestMediaMetadataAndTime(t *testing.T) {
	if s := mediaLabel(strings.Repeat("ёж\n", 200)); len([]rune(s)) > 96 || strings.Contains(s, "\n") {
		t.Fatal(s)
	}
	now := time.Unix(1740000000, 0)
	if got := mediaTicks(30e7, 0, 60e7, now.Add(-4*time.Second), now, 1); got != 34e7 {
		t.Fatal(got)
	}
	if got := mediaTicks(59e7, 0, 60e7, now.Add(-4*time.Second), now, 1); got != 60e7 {
		t.Fatal(got)
	}
}
