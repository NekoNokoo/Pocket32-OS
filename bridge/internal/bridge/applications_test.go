package bridge

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"pocket32.local/pocket32/protocol"
)

func TestInstalledApplicationsAreStudioOnly(t *testing.T) {
	server, codes, _ := startTestBridge(t)
	studio, _ := pair(t, server, "studio", codes.Studio)
	device, _ := pair(t, server, "device", codes.Device)
	request, err := os.ReadFile("../../../protocol/testdata/installed-applications-request.json")
	if err != nil {
		t.Fatal(err)
	}
	query, err := protocol.Decode[applicationQuery](request)
	if err != nil {
		t.Fatal(err)
	}
	send(t, studio, "application.list", "installed", query)
	response := readType(t, studio, "application.list.result")
	page, err := protocol.Decode[applicationPage](response.Payload)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("../../../protocol/testdata/installed-applications-result.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := protocol.Decode[applicationPage](fixture)
	if err != nil || !reflect.DeepEqual(page, want) {
		t.Fatalf("expected the filtered mock application, got %s (%v)", response.Payload, err)
	}
	send(t, studio, "application.list", "malformed", map[string]any{"offset": -1})
	requireErrorCode(t, readType(t, studio, "error"), "invalid_payload")
	send(t, studio, "application.list", "invalid-refresh", map[string]any{"offset": 32, "refresh": true})
	requireErrorCode(t, readType(t, studio, "error"), "invalid_payload")
	send(t, device, "application.list", "installed", query)
	requireErrorCode(t, readType(t, device, "error"), "forbidden")
	endpoint := &DeviceEndpoint{}
	response, _ = endpoint.handle(credential{role: "device"}, protocol.NewMessage("application.list", "lan", query))
	requireErrorCode(t, response, "forbidden")
}

func TestApplicationPagesNormalizeAndStayWithinMessageLimit(t *testing.T) {
	long := strings.Repeat("&", 188)
	items := make([]installedApplication, 0, applicationPageSize+4)
	for i := 0; i <= applicationPageSize; i++ {
		items = append(items, installedApplication{
			Name: fmt.Sprintf("%s%03d", long, i), Version: strings.Repeat("&", 48), Publisher: strings.Repeat("&", 128), Source: "desktop",
		})
	}
	items = append(items, items[0], installedApplication{Name: "test\x00", Source: "desktop"}, installedApplication{Name: `C:\private`, Source: "desktop"})
	page := listApplicationPage(applicationSnapshot{Items: items, Partial: true}, applicationQuery{})
	if len(page.Applications) != applicationPageSize || page.Next == nil || !page.Partial {
		t.Fatalf("incorrect first page: %d applications, cursor %v, partial %v", len(page.Applications), page.Next, page.Partial)
	}
	if size := len(protocol.NewMessage("application.list.result", "cursor", page).Payload); size >= 96*1024-256 {
		t.Fatalf("page exceeds message budget: %d", size)
	}
	last := listApplicationPage(applicationSnapshot{Items: items}, applicationQuery{Offset: *page.Next})
	if len(last.Applications) != 1 || last.Next != nil || last.Applications[0] == page.Applications[0] {
		t.Fatalf("incorrect final page: %+v", last)
	}
}
