package bridge

import (
	"strings"
	"testing"

	"pocket32.local/pocket32/protocol"
)

func TestProcessListIsStudioOnly(t *testing.T) {
	server, codes, _ := startTestBridge(t)
	studio, _ := pair(t, server, "studio", codes.Studio)
	device, _ := pair(t, server, "device", codes.Device)
	send(t, studio, "process.list", "processes", map[string]string{"query": "PLAYER"})
	response := readType(t, studio, "process.list.result")
	page, err := protocol.Decode[processPage](response.Payload)
	if err != nil || len(page.Processes) != 1 || page.Processes[0].Name != "demo-player.exe" || page.Next != nil {
		t.Fatalf("expected the filtered mock process, got %s (%v)", response.Payload, err)
	}
	send(t, studio, "process.list", "malformed", map[string]any{"after": -1})
	requireErrorCode(t, readType(t, studio, "error"), "invalid_payload")
	send(t, device, "process.list", "processes", struct{}{})
	requireErrorCode(t, readType(t, device, "error"), "forbidden")
	endpoint := &DeviceEndpoint{}
	response, _ = endpoint.handle(credential{role: "device"}, protocol.NewMessage("process.list", "lan", struct{}{}))
	requireErrorCode(t, response, "forbidden")
}

func TestProcessPagesRespectWireLimitAndKeepPIDZero(t *testing.T) {
	items := make([]processSummary, processPageSize+3)
	for i := range items {
		items[i] = processSummary{PID: uint32(len(items) - i - 1), Name: strings.Repeat("&", 259), Threads: 100}
	}
	items[0].Name = `C:\private\path.exe`
	page := listProcessPage(items, processQuery{})
	if len(page.Processes) != processPageSize || page.Processes[0].PID != 0 || page.Next == nil {
		t.Fatalf("incorrect first page: %d processes and cursor %v", len(page.Processes), page.Next)
	}
	if size := len(protocol.NewMessage("process.list.result", "cursor", page).Payload); size >= 96*1024-256 {
		t.Fatalf("page exceeds message budget: %d", size)
	}
	tail := listProcessPage(items, processQuery{After: page.Next})
	if len(tail.Processes) != 2 || tail.Next != nil || tail.Processes[0].PID != *page.Next+1 {
		t.Fatalf("incorrect last page: %+v", tail)
	}
}
