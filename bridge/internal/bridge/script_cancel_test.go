package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"pocket32.local/pocket32/protocol"
)

type cancellableScriptHost struct {
	scriptReportHost
	stop <-chan struct{}
}

func (h cancellableScriptHost) executeScriptPreview(ctx context.Context, _ string, report *scriptReport) (ActionResult, error) {
	report.Stdout = "before cancellation"
	select {
	case <-ctx.Done():
		return ActionResult{}, ctx.Err()
	case <-h.stop:
		return ActionResult{}, errors.New("test stopped")
	}
}

func TestScriptPreviewCancelRequiresTheOwningStudioSession(t *testing.T) {
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	server, _, err := New("127.0.0.1:47322", store, cancellableScriptHost{stop: stop}, nil)
	if err != nil {
		t.Fatal(err)
	}
	studio := credential{role: "studio", revoked: make(chan struct{})}
	otherStudio := credential{role: "studio", revoked: make(chan struct{})}
	device := credential{role: "device", revoked: make(chan struct{})}
	fixture, err := os.ReadFile("../../../protocol/testdata/script-cancel.json")
	if err != nil {
		t.Fatal(err)
	}
	request, err := protocol.Decode[protocol.MacroCancel](fixture)
	if err != nil {
		t.Fatal(err)
	}
	preview := protocol.NewMessage("action.preview", request.RequestID, map[string]any{"id": "demo.ping", "revision": 1})
	response, pending := server.handle(studio, preview)
	if response.Type != "action.started" || pending == nil {
		t.Fatalf("preview did not start: %+v", response)
	}
	cancel := protocol.NewMessage("script.cancel", "cancel", request)
	response, _ = server.handle(device, cancel)
	requireErrorCode(t, response, "forbidden")
	response, _ = (&DeviceEndpoint{}).handle(device, cancel)
	requireErrorCode(t, response, "forbidden")
	response, _ = server.handle(otherStudio, cancel)
	requireErrorCode(t, response, "action_not_found")
	response, _ = server.handle(studio, protocol.NewMessage("script.cancel", "invalid", map[string]string{"requestId": "../preview"}))
	requireErrorCode(t, response, "invalid_payload")
	response, _ = server.handle(studio, cancel)
	ack, err := protocol.Decode[protocol.MacroCancel](response.Payload)
	if err != nil || response.Type != "script.cancel.accepted" || ack.RequestID != request.RequestID {
		t.Fatalf("cancellation was not accepted: %+v (%v)", response, err)
	}
	waitForScriptReportTestAction(t, pending)
	result, err := protocol.Decode[scriptActionResult](pending.result.Payload)
	if err != nil || pending.result.Type != "action.failed" || result.Message != "Сценарий остановлен" ||
		result.Script.Stdout != "before cancellation" || result.Script.ExitCode != nil {
		t.Fatalf("unexpected cancellation result: %+v (%v)", result, err)
	}
	response, _ = server.handle(studio, cancel)
	requireErrorCode(t, response, "action_finished")
	close(studio.revoked)
	response, _ = server.handle(studio, cancel)
	requireErrorCode(t, response, "auth_failed")
}

func TestScriptCancelRejectsUnrelatedPreview(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	server, _, err := New("127.0.0.1:47322", store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	studio := credential{role: "studio", revoked: make(chan struct{})}
	preview := protocol.NewMessage("action.preview", "ordinary", map[string]any{"id": "demo.ping", "revision": 1})
	_, pending := server.handle(studio, preview)
	if pending == nil {
		t.Fatal("diagnostic action did not start")
	}
	response, _ := server.handle(studio, protocol.NewMessage("script.cancel", "cancel", map[string]string{"requestId": "ordinary"}))
	requireErrorCode(t, response, "action_not_cancellable")
	waitForScriptReportTestAction(t, pending)
}
