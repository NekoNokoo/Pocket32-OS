package bridge

import (
	"encoding/base64"
	"pocket32.local/pocket32/bridge/internal/language"
	"slices"

	"pocket32.local/pocket32/protocol"
)

type actionIconProvider interface {
	actionIcon(id string) (protocol.ImageAsset, error)
}

func (s *Server) importActionIcon(m protocol.Message) protocol.Message {
	body, err := protocol.Decode[actionRequest](m.Payload)
	if err != nil || !actionIdentifier.MatchString(body.ID) {
		return failure(m.RequestID, "invalid_payload", language.T("Укажите идентификатор действия"))
	}
	if app, ok := s.approvedApp(body.ID); ok {
		asset, err := s.host.(appHost).appIcon(app)
		if err != nil {
			return failure(m.RequestID, "icon_unavailable", language.T("Значок недоступен"))
		}
		return protocol.NewMessage("asset.actionIcon.result", m.RequestID, map[string]protocol.ImageAsset{"asset": asset})
	}
	provider, supported := s.host.(actionIconProvider)
	if !supported {
		return failure(m.RequestID, "unsupported_host", language.T("Импорт значков доступен в Windows Bridge"))
	}
	if !s.host.Allows(body.ID) || !slices.ContainsFunc(s.host.Catalog(), func(a ActionInfo) bool {
		return a.ID == body.ID && a.Kind == "application"
	}) {
		return failure(m.RequestID, "action_not_allowed", language.T("Выберите приложение из каталога Bridge"))
	}
	asset, err := provider.actionIcon(body.ID)
	if err != nil {
		return failure(m.RequestID, "icon_unavailable", language.T("Не удалось получить встроенный значок приложения"))
	}
	return protocol.NewMessage("asset.actionIcon.result", m.RequestID, struct {
		Asset protocol.ImageAsset `json:"asset"`
	}{Asset: asset})
}

func packActionIcon(name string, width, height int, bgra []byte) protocol.ImageAsset {
	stride := (width + 7) / 8
	packed := make([]byte, stride*height)
	bayer := [4][4]int{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}
	for y := range height {
		for x := range width {
			pixel := (y*width + x) * 4
			luminance := 2126*int(bgra[pixel+2]) + 7152*int(bgra[pixel+1]) + 722*int(bgra[pixel])
			threshold := bayer[y%4][x%4]*16 + 8
			if luminance < threshold*10000 {
				packed[y*stride+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return protocol.ImageAsset{Name: name, Width: width, Height: height, Bits: base64.StdEncoding.EncodeToString(packed)}
}
