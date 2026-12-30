package protocol

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	ProfileVersion    = 3
	maxImageAssets    = 8
	maxImageDimension = 800
	maxImagePixels    = 384000
	maxImageBytes     = 48000
)

type Profile struct {
	Version     int                   `json:"version"`
	ID          string                `json:"id"`
	Title       string                `json:"title"`
	Orientation string                `json:"orientation"`
	RefreshMS   int                   `json:"refreshMs"`
	Pages       []Page                `json:"pages"`
	Buttons     map[string]Binding    `json:"buttons,omitempty"`
	Assets      map[string]ImageAsset `json:"assets,omitempty"`
}

type ImageAsset struct {
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Bits   string `json:"bits"`
}

type Page struct {
	Island          string `json:"island,omitempty"`
	Theme           string `json:"theme,omitempty"`
	Indicators      *int   `json:"indicators,omitempty"`
	Dots            *bool  `json:"dots,omitempty"`
	PreferredSource string `json:"preferredSource,omitempty"`

	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Widgets []Widget `json:"widgets"`
}

type WidgetStyle struct {
	Card     string `json:"card,omitempty"`
	Radius   *int   `json:"radius,omitempty"`
	Stroke   *int   `json:"stroke,omitempty"`
	Align    string `json:"align,omitempty"`
	Symbol   string `json:"symbol,omitempty"`
	Title    *bool  `json:"title,omitempty"`
	Units    *bool  `json:"units,omitempty"`
	Density  string `json:"density,omitempty"`
	Layout   string `json:"layout,omitempty"`
	Min      *int   `json:"min,omitempty"`
	Max      *int   `json:"max,omitempty"`
	Interval *int   `json:"interval,omitempty"`
}
type Widget struct {
	Style    *WidgetStyle `json:"style,omitempty"`
	ID       string       `json:"id"`
	Kind     string       `json:"kind"`
	Label    string       `json:"label"`
	X        int          `json:"x"`
	Y        int          `json:"y"`
	W        int          `json:"w"`
	H        int          `json:"h"`
	Source   string       `json:"source,omitempty"`
	Target   string       `json:"target,omitempty"`
	Icon     *string      `json:"icon,omitempty"`
	Group    *string      `json:"group,omitempty"`
	FontSize *int         `json:"fontSize,omitempty"`
}

type Binding struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
}

var buttonName = regexp.MustCompile(`^(left|right|home)\.(short|long|double)$`)

//go:embed default-profile.json
var defaultProfile []byte

func DefaultProfile() Profile {
	p, err := Decode[Profile](defaultProfile)
	if err != nil {
		panic(err)
	}
	return p
}

func validLabel(label string, max int) bool {
	return strings.TrimSpace(label) != "" &&
		utf8.RuneCountInString(label) <= max &&
		strings.IndexFunc(label, unicode.IsControl) == -1
}

func Validate(p Profile) error {
	if (p.Version != 1 && p.Version != 2 && p.Version != ProfileVersion) || !identifier.MatchString(p.ID) || !validLabel(p.Title, 60) {
		return errors.New("invalid profile version, ID or title")
	}
	var width, height int
	switch p.Orientation {
	case "portrait":
		width, height = 480, 800
	case "landscape":
		width, height = 800, 480
	default:
		return errors.New("invalid orientation")
	}
	if p.RefreshMS < 250 || p.RefreshMS > 10000 || len(p.Pages) < 1 || len(p.Pages) > 12 || len(p.Buttons) > 9 {
		return errors.New("invalid refresh interval, page count or button count")
	}
	if err := validateAssets(p.Assets); err != nil {
		return err
	}
	pages := make(map[string]bool, len(p.Pages))
	for i, page := range p.Pages {
		if p.Version < 3 && (page.Island != "" || page.Dots != nil || page.Theme != "" || page.Indicators != nil || page.PreferredSource != "") || page.Island != "" && page.Island != "full" && page.Island != "compact" && page.Island != "hidden" ||
			page.Theme != "" && page.Theme != "outline" && page.Theme != "plain" && page.Theme != "black" ||
			page.Indicators != nil && (*page.Indicators < 0 || *page.Indicators > 31) ||
			page.PreferredSource != "" && !validLabel(page.PreferredSource, 128) {
			return errors.New("invalid page settings")
		}
		if pages[page.ID] || !identifier.MatchString(page.ID) || !validLabel(page.Title, 60) ||
			page.Widgets == nil || len(page.Widgets) > 32 {
			return fmt.Errorf("invalid page %d", i+1)
		}
		pages[page.ID] = true
	}

	for i, page := range p.Pages {
		widgets := make(map[string]bool, len(page.Widgets))
		groups := make(map[string]int)
		for j, w := range page.Widgets {
			if s := w.Style; s != nil && (p.Version < 3 || s.Card != "" && s.Card != "outline" && s.Card != "plain" && s.Card != "black" && s.Card != "pill" ||
				s.Radius != nil && (*s.Radius < 0 || *s.Radius > 100) ||
				s.Stroke != nil && (*s.Stroke < 0 || *s.Stroke > 6) ||
				s.Align != "" && s.Align != "left" && s.Align != "center" && s.Align != "right" ||
				s.Symbol != "" && !identifier.MatchString(s.Symbol) ||
				s.Density != "" && s.Density != "compact" && s.Density != "normal" && s.Density != "airy" ||
				s.Layout != "" && s.Layout != "auto" && s.Layout != "dots" && s.Layout != "solid" && s.Layout != "segments" && s.Layout != "absolute" && s.Layout != "both" && s.Layout != "right" && s.Layout != "below" && s.Layout != "time" && s.Layout != "date" && s.Layout != "icon" && s.Layout != "text" && s.Layout != "horizontal" && s.Layout != "tile" ||
				s.Min != nil && (*s.Min < 0 || *s.Min > 1000000) ||
				s.Max != nil && (*s.Max < 1 || *s.Max > 1000000) ||
				s.Interval != nil && (*s.Interval < 250 || *s.Interval > 60000) || s.Min != nil && (s.Max != nil && *s.Max <= *s.Min || s.Max == nil && *s.Min >= 100)) {
				return errors.New("invalid widget style")
			}
			labelValid := validLabel(w.Label, 80) || (w.Label == "" && w.Icon != nil)
			if widgets[w.ID] || !identifier.MatchString(w.ID) || !labelValid ||
				w.W < 48 || w.H < 40 || w.W > width || w.H > height ||
				w.X < 0 || w.Y < 0 || w.X > width-w.W || w.Y > height-w.H ||
				!validWidget(w, pages, p.Assets, p.Version) {
				return fmt.Errorf("invalid widget %d on page %d", j+1, i+1)
			}
			if w.FontSize != nil && (p.Version < 2 || *w.FontSize < 10 || *w.FontSize > 64 ||
				w.Kind == "image" || w.Kind == "separator") {
				return fmt.Errorf("invalid font size on widget %d on page %d", j+1, i+1)
			}
			widgets[w.ID] = true
			if w.Group != nil {
				if !identifier.MatchString(*w.Group) {
					return fmt.Errorf("invalid group on widget %d on page %d", j+1, i+1)
				}
				groups[*w.Group]++
			}
		}
		for _, count := range groups {
			if count < 2 {
				return fmt.Errorf("each group on page %d must contain at least two widgets", i+1)
			}
		}
	}
	for gesture, binding := range p.Buttons {
		if !buttonName.MatchString(gesture) || !validBinding(binding, pages) {
			return errors.New("invalid physical button assignment")
		}
	}
	return nil
}

func validateAssets(assets map[string]ImageAsset) error {
	if len(assets) > maxImageAssets {
		return errors.New("too many image assets")
	}
	totalBytes := 0
	for id, asset := range assets {
		if !identifier.MatchString(id) {
			return errors.New("invalid image asset ID")
		}
		if !validLabel(asset.Name, 80) {
			return fmt.Errorf("invalid name for image asset %q", id)
		}
		if asset.Width < 1 || asset.Width > maxImageDimension ||
			asset.Height < 1 || asset.Height > maxImageDimension ||
			asset.Width*asset.Height > maxImagePixels {
			return fmt.Errorf("invalid dimensions for image asset %q", id)
		}
		stride := (asset.Width + 7) / 8
		size := stride * asset.Height
		totalBytes += size
		if totalBytes > maxImageBytes {
			return errors.New("image assets exceed the packed-byte budget")
		}
		if len(asset.Bits) != base64.StdEncoding.EncodedLen(size) {
			return fmt.Errorf("invalid encoded length for image asset %q", id)
		}
		// Strict rejects non-zero base64 padding bits. The paired length checks
		// also disallow line breaks, which the base64 decoder otherwise ignores.
		data, err := base64.StdEncoding.Strict().DecodeString(asset.Bits)
		if err != nil || len(data) != size {
			return fmt.Errorf("invalid base64 raster for image asset %q", id)
		}
		if remainder := asset.Width % 8; remainder != 0 {
			padding := byte(0xff >> remainder)
			for end := stride - 1; end < len(data); end += stride {
				if data[end]&padding != 0 {
					return fmt.Errorf("non-zero row padding for image asset %q", id)
				}
			}
		}
	}
	return nil
}

var logicalCPUSource = regexp.MustCompile(`^cpu\.logical\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.percent$`)

func IsLogicalCPUSource(source string) bool {
	return logicalCPUSource.MatchString(source)
}

func validWidget(w Widget, pages map[string]bool, assets map[string]ImageAsset, version int) bool {
	if w.Icon != nil {
		if _, found := assets[*w.Icon]; w.Kind != "action" || !found {
			return false
		}
	}
	switch w.Kind {
	case "text", "clock", "separator", "status":
		return w.Source == "" && w.Target == ""
	case "media":
		return version >= 3 && w.Source == "" && w.Target == ""
	case "metric", "progress", "gauge", "history":
		if w.Kind == "history" && version < 3 {
			return false
		}
		if w.Target != "" {
			return false
		}
		switch w.Source {
		case "reader.battery.percent", "audio.volume.percent", "disk.system.used.percent":
			return version >= 3
		case "cpu.percent", "ram.percent", "gpu.percent", "gpu.vram.percent", "system.battery.percent":
			return true
		case "ram.total.gib", "ram.used.gib", "ram.available.gib", "disk.system.total.gib", "disk.system.free.gib",
			"disk.system.read.mibps", "disk.system.write.mibps", "network.recv.mibps", "network.send.mibps", "network.link",
			"system.uptime.min", "system.power.state", "cpu.frequency.mhz", "cpu.temperature.celsius", "cpu.package.watts",
			"gpu.radeon.temperature.celsius", "gpu.radeon.hotspot.celsius", "gpu.radeon.frequency.mhz", "gpu.radeon.package.watts", "gpu.radeon.fan.rpm",
			"disk.temperature.celsius", "disk.system.temperature.celsius":
			return w.Kind == "metric" || version >= 3 && w.Source != "network.link" && w.Source != "system.power.state"
		}
		return IsLogicalCPUSource(w.Source)
	case "image":
		_, exists := assets[w.Target]
		return w.Source == "" && exists
	case "action", "page":
		return w.Source == "" && validBinding(Binding{Kind: w.Kind, Target: w.Target}, pages)
	default:
		return false
	}
}

func validBinding(binding Binding, pages map[string]bool) bool {
	switch binding.Kind {
	case "home", "next", "previous":
		return binding.Target == ""
	case "page":
		return pages[binding.Target]
	case "action":
		return identifier.MatchString(binding.Target)
	default:
		return false
	}
}

func (p Profile) HasAction(id string) bool {
	for _, page := range p.Pages {
		for _, w := range page.Widgets {
			if w.Kind == "media" {
				switch id {
				case "media.play_pause", "media.next", "media.previous", "media.volume_down", "media.volume_up", "media.mute":
					return true
				}
			}
			if w.Kind == "action" && w.Target == id {
				return true
			}
		}
	}
	for _, binding := range p.Buttons {
		if binding.Kind == "action" && binding.Target == id {
			return true
		}
	}
	return false
}
