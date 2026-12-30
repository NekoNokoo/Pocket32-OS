package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pocket32.local/pocket32/protocol"
)

func TestWindowsOpenActionsCanBeUsedInMacros(t *testing.T) {
	data, err := os.ReadFile("../../../protocol/testdata/windows-open-actions.json")
	if err != nil {
		t.Fatal(err)
	}
	items, err := parseWindowsActions(data)
	if err != nil || len(items) != 4 || !macroLeafKind(items[0].Kind) || items[2].URL == nil {
		t.Fatalf("expected the open catalog and macro, got %+v (%v)", items, err)
	}
}

type openCatalog struct{ MockHost }

func (openCatalog) Catalog() []ActionInfo {
	return []ActionInfo{{ID: "demo.ping", Label: "Open example", Kind: "open"}}
}

func TestWindowsOpenActionRequiresExplicitLANApproval(t *testing.T) {
	record := Record{Revision: 1, Profile: protocol.DefaultProfile()}
	for _, approved := range []bool{false, true} {
		var ids []string
		if approved {
			ids = []string{"demo.ping"}
		}
		store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
		if err != nil {
			t.Fatal(err)
		}
		server, _, err := New("127.0.0.1:47322", store, openCatalog{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		device, _, err := server.NewDeviceEndpoint("127.0.0.1:47323", ids)
		if err != nil {
			t.Fatal(err)
		}
		items, err := protocol.Decode[protocol.DeviceLaunchers](device.launchersMessage(record).Payload)
		if err != nil {
			t.Fatal(err)
		}
		if approved {
			if len(items.Items) != 1 || items.Items[0].ID != "demo.ping" || items.Items[0].Kind != "application" {
				t.Fatalf("expected the approved ID in the application menu, got %+v", items)
			}
			request := protocol.NewMessage("action.execute", "inline", map[string]string{"id": "demo.ping", "url": "https://example.com"})
			response, _ := device.handle(credential{role: "device"}, request)
			requireErrorCode(t, response, "invalid_payload")
		} else if len(items.Items) != 0 {
			t.Fatalf("unexpected default approval: %+v", items)
		}
		request := protocol.NewMessage("action.execute", "launch", map[string]string{"id": "demo.ping"})
		response, pending := device.handle(credential{role: "device"}, request)
		if !approved {
			requireErrorCode(t, response, "action_not_allowed")
			continue
		}
		if response.Type != "action.started" || pending == nil {
			t.Fatalf("approved open ID was not started: %+v", response)
		}
		select {
		case <-pending.done:
			if pending.result.Type != "action.completed" {
				t.Fatalf("approved open ID did not complete: %+v", pending.result)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("mock action did not complete")
		}
	}
}

func TestWindowsOpenActionsRejectAmbiguousAndUnsafeTargets(t *testing.T) {
	for name, entry := range map[string]map[string]any{
		"both targets":    {"path": `C:\notes.txt`, "url": "https://example.com"},
		"missing target":  {},
		"unc path":        {"path": `\\server\share\notes.txt`},
		"alternate data":  {"path": `C:\doc.txt:run`},
		"parent segment":  {"path": `C:\etc\..\report.txt`},
		"reserved device": {"path": `C:\CON.txt`},
		"custom scheme":   {"url": "ms-settings:network"},
		"file url":        {"url": "file:///c:/report.txt"},
		"opaque url":      {"url": "https:example.com"},
		"no host":         {"url": "https:///path"},
		"credentials":     {"url": "https://user:pass@example.com"},
		"quoted url":      {"url": `https://example.com/"`},
		"backslash url":   {"url": `https://example.com/\x`},
		"arguments":       {"url": "https://example.com", "args": []string{}},
		"verb":            {"url": "https://example.com", "command": "runas"},
		"url on exe":      {"kind": "application", "path": `C:\app.exe`, "url": "https://example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			entry["id"] = "open.test"
			entry["label"] = "Test"
			if entry["kind"] == nil {
				entry["kind"] = "open"
			}
			data, err := json.Marshal(map[string]any{"actions": []any{entry}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parseWindowsActions(data); err == nil {
				t.Fatal("accepted an invalid open action")
			}
		})
	}
}
