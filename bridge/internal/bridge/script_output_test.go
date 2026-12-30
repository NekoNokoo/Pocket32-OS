package bridge

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"pocket32.local/pocket32/protocol"
)

func TestScriptOutputReadsBeyondItsRetentionLimit(t *testing.T) {
	var stream scriptOutputBuffer
	input := strings.Repeat("\n", maxScriptStreamBytes*2)
	if n, err := io.Copy(&stream, strings.NewReader(input)); err != nil || n != int64(len(input)) {
		t.Fatalf("output was not drained: %d bytes (%v)", n, err)
	}
	if stream.data.Len() != maxScriptStreamBytes || !stream.truncated {
		t.Fatalf("capture size %d, truncated %v", stream.data.Len(), stream.truncated)
	}
	output := scriptReport{Stdout: stream.data.String(), Stderr: stream.data.String(), Truncated: true}
	if size := len(protocol.NewMessage("action.failed", "script", scriptActionResult{ID: "demo.ping", Message: "failed", Script: output}).Payload); size >= 96*1024-256 {
		t.Fatalf("script output exceeds message budget: %d bytes", size)
	}
}

func TestScriptOutputDecodesUTF8AndUTF16(t *testing.T) {
	for _, data := range [][]byte{
		[]byte("\xef\xbb\xbfПривет"),
		{0xff, 0xfe, 0x1f, 4, 0x40, 4, 0x38, 4, 0x32, 4, 0x35, 4, 0x42, 4},
		{0xfe, 0xff, 4, 0x1f, 4, 0x40, 4, 0x38, 4, 0x32, 4, 0x35, 4, 0x42},
	} {
		if got := scriptOutputText(data, nil); got != "Привет" {
			t.Fatalf("decoded %x as %q", data, got)
		}
	}
	if got := scriptOutputText([]byte{0x80}, func([]byte) string { return "legacy" }); got != "legacy" {
		t.Fatalf("legacy encoding was not used: %q", got)
	}
}

type scriptReportHost struct{ MockHost }

func (scriptReportHost) Catalog() []ActionInfo {
	return []ActionInfo{{ID: "demo.ping", Label: "Script report fixture", Kind: "script"}}
}

func (scriptReportHost) executeScriptPreview(_ context.Context, _ string, report *scriptReport) (ActionResult, error) {
	code := 7
	*report = scriptReport{Stdout: "report\n", Stderr: "diagnostic\n", ExitCode: &code}
	return ActionResult{}, errors.New("internal launcher failure")
}

func TestScriptReportIsScopedToTheStudioPreviewSession(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	server, _, err := New("127.0.0.1:47322", store, scriptReportHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	studio := credential{role: "studio", revoked: make(chan struct{})}
	device := credential{role: "device", revoked: make(chan struct{})}
	request := protocol.NewMessage("action.preview", "preview", map[string]any{"id": "demo.ping", "revision": 1})
	response, pending := server.handle(studio, request)
	if response.Type != "action.started" || pending == nil {
		t.Fatalf("preview did not start: %+v", response)
	}
	waitForScriptReportTestAction(t, pending)
	found, err := protocol.Decode[scriptActionResult](pending.result.Payload)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("../../../protocol/testdata/script-preview-result.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := protocol.Decode[scriptActionResult](fixture)
	if err != nil || pending.result.Type != "action.failed" || !reflect.DeepEqual(found, want) {
		t.Fatalf("unexpected captured result: %+v (%v)", found, err)
	}
	if replay, pending := server.handle(studio, request); pending != nil || replay.Type != "action.failed" {
		t.Fatalf("same Studio session lost its terminal result: %+v", replay)
	}
	response, _ = server.handle(device, request)
	requireErrorCode(t, response, "forbidden")
	close(studio.revoked)
	response, _ = server.handle(studio, request)
	requireErrorCode(t, response, "auth_failed")
	replacement := credential{role: "studio", revoked: make(chan struct{})}
	server.actionMu.Lock()
	server.lastAction = time.Time{}
	server.actionMu.Unlock()
	response, replacementAction := server.handle(replacement, request)
	if response.Type != "action.started" || replacementAction == nil || replacementAction == pending {
		t.Fatalf("replacement Studio accessed an earlier preview: %+v", response)
	}
	waitForScriptReportTestAction(t, replacementAction)

	server.actionMu.Lock()
	server.lastAction = time.Time{}
	server.actionMu.Unlock()
	response, pending = server.handle(device, protocol.NewMessage("action.execute", "preview", actionRequest{ID: "demo.ping"}))
	if response.Type != "action.started" || pending == nil {
		t.Fatalf("device action did not start: %+v", response)
	}
	waitForScriptReportTestAction(t, pending)
	if result, err := protocol.Decode[ActionResult](pending.result.Payload); err != nil || result.ID != "demo.ping" {
		t.Fatalf("ordinary device result changed: %+v (%v)", result, err)
	}
	log, err := os.ReadFile(store.path + ".audit.jsonl")
	if err != nil || strings.Contains(string(log), "diagnostic") || strings.Contains(string(log), "report") {
		t.Fatalf("script output reached the audit log: %s (%v)", log, err)
	}
}

func waitForScriptReportTestAction(t *testing.T, pending *recordedAction) {
	t.Helper()
	select {
	case <-pending.done:
	case <-time.After(2 * time.Second):
		t.Fatal("mock action did not complete")
	}
}
