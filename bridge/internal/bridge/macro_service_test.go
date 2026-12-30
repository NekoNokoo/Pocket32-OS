package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"pocket32.local/pocket32/protocol"
)

func TestStudioMacroLifecycle(t *testing.T) {
	studioMacros, err := os.ReadFile("../../../protocol/testdata/studio-macros.json")
	if err != nil {
		t.Fatal(err)
	}
	server, codes, path := startTestBridge(t)
	studio, token := pair(t, server, "studio", codes.Studio)
	device, _ := pair(t, server, "device", codes.Device)
	send(t, device, "macro.list", "no-access", struct{}{})
	requireErrorCode(t, readType(t, device, "error"), "forbidden")

	send(t, studio, "macro.save", "save", json.RawMessage(studioMacros))
	saved := readType(t, studio, "macro.saved")
	if saved.RequestID != "save" {
		t.Fatalf("unexpected save response: %+v", saved)
	}
	actions := readType(t, studio, "action.catalog")
	if !actionCatalogHasID(t, actions, "macro.test") {
		actions = readType(t, studio, "action.catalog")
	}
	if !actionCatalogHasID(t, actions, "macro.test") {
		t.Fatalf("macro missing from action catalog: %s", actions.Payload)
	}

	send(t, studio, "macro.save", "stale", json.RawMessage(studioMacros))
	requireErrorCode(t, readType(t, studio, "error"), "conflict")
	send(t, studio, "macro.save", "inject", json.RawMessage(`{"revision":2,"macros":[{"id":"macro.inject","label":"Произвольная команда","onError":"stop","steps":[{"action":"demo.ping","args":["override"]}]}]}`))
	requireErrorCode(t, readType(t, studio, "error"), "invalid_payload")
	send(t, studio, "macro.save", "missing", json.RawMessage(`{"revision":2,"macros":[{"id":"macro.nested","label":"Вложенный","onError":"stop","steps":[{"action":"macro.test"}]}]}`))
	requireErrorCode(t, readType(t, studio, "error"), "invalid_macro")

	send(t, studio, "macro.run", "run", map[string]any{"id": "macro.test", "revision": 2})
	readType(t, studio, "action.started")
	progress := readType(t, studio, "action.progress")
	state, err := protocol.Decode[protocol.MacroProgress](progress.Payload)
	if err != nil || progress.RequestID != "run" || state != (protocol.MacroProgress{Processed: 1, Total: 2}) {
		t.Fatalf("unexpected progress response: %+v", progress)
	}
	resumed := dial(t, server, server.URL)
	send(t, resumed, "auth", "auth", map[string]string{"token": token})
	readType(t, resumed, "auth")
	send(t, resumed, "macro.run", "run", map[string]any{"id": "macro.test", "revision": 2})
	readType(t, resumed, "action.started")
	send(t, resumed, "macro.cancel", "cancel", map[string]string{"requestId": "run"})
	readType(t, resumed, "macro.cancelled")
	terminal := readType(t, resumed, "action.failed")
	result, err := protocol.Decode[ActionResult](terminal.Payload)
	if err != nil || terminal.RequestID != "run" || result.Message != "Макрос отменён" {
		t.Fatalf("unexpected cancel response: %+v", terminal)
	}

	restarted := httptest.NewUnstartedServer(nil)
	t.Cleanup(restarted.Close)
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	core, freshCodes, err := New(restarted.Listener.Addr().String(), store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	restarted.Config.Handler = core
	restarted.Start()
	fresh, _ := pair(t, restarted, "studio", freshCodes.Studio)
	if !actionCatalogHasID(t, readType(t, fresh, "action.catalog"), "macro.test") {
		t.Fatal("saved macro did not survive Bridge restart")
	}
	send(t, fresh, "macro.list", "list", struct{}{})
	catalog := readType(t, fresh, "macro.catalog")
	var payload struct {
		Revision uint64            `json:"revision"`
		Macros   []json.RawMessage `json:"macros"`
	}
	if err := json.Unmarshal(catalog.Payload, &payload); err != nil || payload.Revision != 2 || len(payload.Macros) != 1 {
		t.Fatalf("unexpected persisted macro catalog: %s", catalog.Payload)
	}
}

func actionCatalogHasID(t *testing.T, message protocol.Message, id string) bool {
	t.Helper()
	var payload struct {
		Actions []ActionInfo `json:"actions"`
	}
	if err := json.Unmarshal(message.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	for _, action := range payload.Actions {
		if action.ID == id {
			return action.Kind == "macro"
		}
	}
	return false
}

type macroHostFunc func(context.Context, string) (ActionResult, error)

func (f macroHostFunc) ExecuteContext(ctx context.Context, id string) (ActionResult, error) {
	return f(ctx, id)
}

func TestStudioMacroErrorPolicyAndDeadline(t *testing.T) {
	first, second := "app.first", "app.second"
	macro := protocol.StudioMacro{
		ID:    "macro.test",
		Steps: []protocol.MacroStep{{Action: &first}, {Action: &second}},
	}
	for _, policy := range []string{"stop", "continue"} {
		t.Run(policy, func(t *testing.T) {
			macro.OnError = policy
			var executed []string
			host := macroHostFunc(func(_ context.Context, id string) (ActionResult, error) {
				executed = append(executed, id)
				if id == first {
					return ActionResult{}, errors.New("test action failure")
				}
				return ActionResult{}, nil
			})
			var progress protocol.MacroProgress
			_, err := executeStudioMacro(context.Background(), macro, host, func(next protocol.MacroProgress) { progress = next })
			want := []string{first}
			var stepError macroStepError
			validError := errors.As(err, &stepError) && stepError.step == 1
			if policy == "continue" {
				want = append(want, second)
				validError = errors.Is(err, errMacroSteps)
			}
			if !validError || !slices.Equal(executed, want) || progress.Processed != len(want) || progress.Failed != 1 {
				t.Fatalf("execution=%v progress=%+v error=%v", executed, progress, err)
			}
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	_, err := executeStudioMacro(ctx, macro, nil, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired macro returned %v", err)
	}
}
