package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"pocket32.local/pocket32/bridge/internal/language"
	"strings"
	"time"
	"unicode"

	"pocket32.local/pocket32/protocol"
)

// MediaSession is immutable once published by a sampler. Missing timeline
// fields distinguish live streams and unsupported players from position zero.
type MediaSession struct {
	Title    string `json:"title,omitempty"`
	Artist   string `json:"artist,omitempty"`
	Album    string `json:"album,omitempty"`
	Source   string `json:"source,omitempty"`
	Playing  *bool  `json:"playing,omitempty"`
	Position *int64 `json:"position,omitempty"`
	Duration *int64 `json:"duration,omitempty"`
	CoverID  string `json:"coverId,omitempty"`
	Cover    string `json:"cover,omitempty"`
}

func (m *MediaSession) forPeer(last *string) *MediaSession {
	if m == nil {
		*last = ""
		return nil
	}
	snapshot := *m
	if *last == snapshot.CoverID {
		snapshot.Cover = ""
	}
	*last = snapshot.CoverID
	return &snapshot
}

type mediaHost interface {
	mediaActions() []ActionInfo
	configureMedia(preferred string, metadata bool)
	sampleMedia(time.Time) (*MediaSession, metricValue)
}

func configureMediaProfile(host HostAdapter, profile protocol.Profile) {
	player, ok := host.(mediaHost)
	if !ok {
		return
	}
	var preferred string
	var metadata bool
	for _, page := range profile.Pages {
		if preferred == "" {
			preferred = page.PreferredSource
		}
		for _, w := range page.Widgets {
			metadata = metadata || w.Kind == "media"
		}
	}
	player.configureMedia(preferred, metadata)
}

// Built-ins are separate from actions.json. An existing user action always
// wins on collision and is never granted LAN rights by the media switch.
func installMediaActions(actions map[string]windowsActionConfig) []ActionInfo {
	var catalog []ActionInfo
	add := func(command, label string) {
		id := "media." + command
		if _, exists := actions[id]; exists {
			return
		}
		catalog = append(catalog, ActionInfo{id, label, "media"})
		actions[id] = windowsActionConfig{ID: id, Label: label, Kind: "media", Command: &command}
	}
	add("play", language.T("Воспроизвести"))
	add("pause", language.T("Пауза"))
	add("play_pause", language.T("Воспроизведение / пауза"))
	add("previous", language.T("Предыдущий трек"))
	add("next", language.T("Следующий трек"))
	add("backward", language.T("Назад на 10 с"))
	add("forward", language.T("Вперёд на 10 с"))
	add("volume_down", language.T("Тише"))
	add("volume_up", language.T("Громче"))
	add("mute", language.T("Звук вкл. / выкл."))
	for i := 0; i <= 100; i++ {
		add(fmt.Sprintf("volume.%d", i), fmt.Sprintf(language.T("Громкость %d%%"), i))
	}
	return catalog
}

func mediaLabel(s string) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	runes = runes[:min(96, len(runes))]
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, string(runes))
}

const ticksPerSecond = 10_000_000

func mediaTicks(pos, start, end int64, updated, now time.Time, rate float64) int64 {
	if !updated.IsZero() && now.After(updated) && rate > 0 && rate <= 16 {
		pos += int64(now.Sub(updated).Seconds() * rate * ticksPerSecond)
	}
	if end > start {
		pos = min(end, pos)
	}
	return max(start, pos)
}

// Center crop, box filter, then ordered dithering at the panel's native depth.
func mediaArtwork(raw []byte) (string, string) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 8<<20 {
		return "", ""
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", ""
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	const size = 128
	var bits [size * size / 8]byte
	threshold := [16]int{0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			left, top := x*side/size, y*side/size
			var gray, n int
			for sy := top; sy < max(top+1, (y+1)*side/size); sy++ {
				for sx := left; sx < max(left+1, (x+1)*side/size); sx++ {
					r, g, blue, a := src.At(x0+sx, y0+sy).RGBA()
					gray += int((54*r+183*g+19*blue)>>16) + int((65535-a)>>8)
					n++
				}
			}
			if gray < n*(8+16*threshold[(y%4)*4+x%4]) {
				bits[(y*size+x)/8] |= 128 >> uint(x%8)
			}
		}
	}
	sum := sha256.Sum256(bits[:])
	return hex.EncodeToString(sum[:8]), base64.StdEncoding.EncodeToString(bits[:])
}
