package bridge

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pocket32.local/pocket32/protocol"
)

func TestActionIconRequest(t *testing.T) {
	asset := protocol.ImageAsset{Name: "Editor", Width: 9, Height: 1, Bits: "gIA="}
	testedHost := &iconTestHost{asset: asset}
	server := Server{host: testedHost}
	out, action := server.handle(credential{role: "studio"}, protocol.NewMessage("asset.actionIcon", "import-editor", actionRequest{ID: "editor"}))
	if action != nil || out.Type != "asset.actionIcon.result" || out.RequestID != "import-editor" {
		t.Fatalf("unexpected response: %+v", out)
	}
	body, err := protocol.Decode[struct {
		Asset protocol.ImageAsset `json:"asset"`
	}](out.Payload)
	if err != nil || body.Asset != asset || testedHost.calls != 1 {
		t.Fatalf("invalid asset response %s: %v; extraction calls: %d", out.Payload, err, testedHost.calls)
	}
}

func TestActionIconRejectsUnapprovedRequestsBeforeExtraction(t *testing.T) {
	for _, test := range []struct {
		name, role, payload, want string
	}{
		{"device", "device", `{"id":"editor"}`, "forbidden"},
		{"path field", "studio", `{"id":"editor","path":"local.exe"}`, "invalid_payload"},
		{"path as ID", "studio", `{"id":"C:\\local.exe"}`, "invalid_payload"},
		{"duplicate ID", "studio", `{"id":"editor","id":"macro"}`, "invalid_payload"},
		{"missing ID", "studio", `{}`, "invalid_payload"},
		{"wrong casing", "studio", `{"ID":"editor"}`, "invalid_payload"},
		{"null ID", "studio", `{"id":null}`, "invalid_payload"},
		{"unknown ID", "studio", `{"id":"missing"}`, "action_not_allowed"},
		{"script", "studio", `{"id":"script"}`, "action_not_allowed"},
		{"media", "studio", `{"id":"media"}`, "action_not_allowed"},
		{"macro", "studio", `{"id":"macro"}`, "action_not_allowed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testedHost := &iconTestHost{}
			server := Server{host: testedHost}
			request := protocol.NewMessage("asset.actionIcon", "import", json.RawMessage(test.payload))
			out, action := server.handle(credential{role: test.role}, request)
			if action != nil || out.Type != "error" || out.RequestID != request.RequestID || testedHost.calls != 0 {
				t.Fatalf("unexpected response %+v; extraction calls: %d", out, testedHost.calls)
			}
			requireErrorCode(t, out, test.want)
		})
	}
}

func TestActionIconSanitizesExtractionFailure(t *testing.T) {
	const privatePath = `C:\private\editor.exe`
	testedHost := &iconTestHost{err: errors.New(privatePath)}
	server := Server{host: testedHost}
	out, action := server.handle(credential{role: "studio"}, protocol.NewMessage("asset.actionIcon", "import", actionRequest{ID: "editor"}))
	if action != nil || out.Type != "error" || out.RequestID != "import" || strings.Contains(string(out.Payload), `private`) {
		t.Fatalf("unexpected failure %+v", out)
	}
	requireErrorCode(t, out, "icon_unavailable")
}

func TestActionIconReportsUnsupportedHost(t *testing.T) {
	server := Server{host: MockHost{}}
	out, action := server.handle(credential{role: "studio"}, protocol.NewMessage("asset.actionIcon", "import", actionRequest{ID: "editor"}))
	if action != nil || out.Type != "error" || out.RequestID != "import" {
		t.Fatalf("unexpected failure %+v", out)
	}
	requireErrorCode(t, out, "unsupported_host")
}

func TestPackActionIconBinaryRasterUsesTopDownPaddedRows(t *testing.T) {
	const width, height = 9, 2
	pixels := make([]byte, width*height*4)
	for index := range pixels {
		pixels[index] = 0xff
	}
	for _, pixel := range []int{0, 8, width + 1} {
		clear(pixels[pixel*4 : pixel*4+3])
	}
	// The threshold is 40 for (2, 0) and (6, 0). Blue sets its bit, while red does not.
	copy(pixels[2*4:], []byte{0xff, 0, 0, 0xff})
	copy(pixels[6*4:], []byte{0, 0, 0xff, 0xff})
	copy(pixels[(width+5)*4:], []byte{0, 0xff, 0, 0xff})
	asset := packActionIcon("Editor", width, height, pixels)
	if asset.Name != "Editor" || asset.Width != width || asset.Height != height {
		t.Fatalf("incorrect image metadata: %+v", asset)
	}
	data, err := base64.StdEncoding.Strict().DecodeString(asset.Bits)
	if err != nil || string(data) != "\xa0\x80\x40\x00" {
		t.Fatalf("wrong packed bytes: %x, %v", data, err)
	}
}

type iconTestHost struct {
	MockHost
	asset protocol.ImageAsset
	err   error
	calls int
}

func (*iconTestHost) Catalog() []ActionInfo {
	return []ActionInfo{
		{ID: "editor", Kind: "application"},
		{ID: "script", Kind: "script"},
		{ID: "media", Kind: "media"},
		{ID: "macro", Kind: "macro"},
	}
}

func (h *iconTestHost) Allows(id string) bool {
	for _, action := range h.Catalog() {
		if action.ID == id {
			return true
		}
	}
	return false
}

func (*iconTestHost) Execute(string) (ActionResult, error) {
	panic("icon import must not execute actions")
}

func (h *iconTestHost) actionIcon(id string) (protocol.ImageAsset, error) {
	h.calls++
	if id != "editor" {
		return protocol.ImageAsset{}, errors.New("unapproved icon request")
	}
	return h.asset, h.err
}
