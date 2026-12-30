package bridge

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pocket32.local/pocket32/protocol"
)

func readAuditEvents(t *testing.T, path string) ([]auditEvent, []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var events []auditEvent
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		var event auditEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			t.Fatalf("audit is not JSON Lines: %v", err)
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return events, data
}

func TestActionAuditSurvivesRestartWithoutExposingRequestOrOutput(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	host := blockingTestHost{calls: make(chan string, 1), release: make(chan struct{})}
	t.Cleanup(func() {
		select {
		case <-host.release:
		default:
			close(host.release)
		}
	})
	server := httptest.NewUnstartedServer(nil)
	core, codes, err := New(server.Listener.Addr().String(), store, host, nil)
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = core
	server.Start()
	t.Cleanup(server.Close)
	device, token := pair(t, server, "device", codes.Device)
	send(t, device, "action.execute", token, map[string]string{"id": "demo.ping"})
	readType(t, device, "action.started")
	select {
	case <-host.calls:
	case <-time.After(time.Second):
		t.Fatal("host did not receive the accepted action")
	}
	path := store.path + ".audit.jsonl"
	events, _ := readAuditEvents(t, path)
	if len(events) != 1 || events[0].Event != "action.started" || events[0].Attempt == "" {
		t.Fatalf("host must start after the durable record, got %+v", events)
	}
	close(host.release)
	readType(t, device, "action.failed")
	send(t, device, "action.execute", token, map[string]string{"id": "demo.ping"})
	readType(t, device, "action.failed")
	events, data := readAuditEvents(t, path)
	if len(events) != 2 || events[1].Event != "action.failed" || events[0].Attempt != events[1].Attempt ||
		events[1].Action != "demo.ping" || events[1].Source != "local" || events[1].Route != "action.execute" {
		t.Fatalf("expected a single correlated execution: %+v", events)
	}
	if strings.Contains(string(data), token) || strings.Contains(string(data), "secrets.ps1") {
		t.Fatal("audit leaked untrusted request content or native output")
	}
	restarted, _, err := New(server.Listener.Addr().String(), store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, action := restarted.runAction(protocol.NewMessage("action.execute", "after-restart", actionRequest{ID: "demo.ping"}))
	if response.Type != "action.started" || action == nil {
		t.Fatalf("restarted Bridge cannot append to history: %+v", response)
	}
	<-action.done
	events, _ = readAuditEvents(t, path)
	if len(events) != 4 || events[1].Event != "action.failed" || events[3].Event != "action.completed" ||
		events[2].Attempt == events[1].Attempt || events[2].Attempt != events[3].Attempt {
		t.Fatalf("restarted Bridge lost or reused the previous execution: %+v", events)
	}
}

func TestAuditUnavailableRejectsExecutionUntilRestored(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	core, _, err := New("127.0.0.1:12345", store, MockHost{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := store.path + ".audit.jsonl"
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	message := protocol.NewMessage("action.execute", "retry", actionRequest{ID: "demo.ping"})
	response, action := core.runAction(message)
	requireErrorCode(t, response, "audit_unavailable")
	if action != nil || len(core.actions) != 0 || core.activeActions != 0 {
		t.Fatal("a rejected audit must leave the action eligible for retry")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	response, action = core.runAction(message)
	if response.Type != "action.started" || action == nil {
		t.Fatalf("same request should succeed after the issue is resolved: %+v", response)
	}
	<-action.done
}

func TestAuditRepairsPartialTailAndRotates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.audit.jsonl")
	log := actionAudit{path: path, maxBytes: 4096}
	event := auditEvent{Version: 1, Attempt: "first", Action: "demo.ping", Event: "action.started", Timestamp: time.Now().UTC()}
	if err := log.append(event); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(`{"incomplete":`); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	event.Event = "action.completed"
	if err := log.append(event); err != nil {
		t.Fatal(err)
	}
	events, data := readAuditEvents(t, path)
	if len(events) != 2 || events[1].Event != "action.completed" {
		t.Fatalf("partial line damaged valid events: %+v", events)
	}
	log.maxBytes = int64(len(data))
	event.Attempt = "after-rotation"
	if err := log.append(event); err != nil {
		t.Fatal(err)
	}
	previous, _ := readAuditEvents(t, path+".1")
	current, _ := readAuditEvents(t, path)
	if len(previous) != 2 || len(current) != 1 || current[0].Attempt != "after-rotation" {
		t.Fatalf("unexpected rotation: %+v %+v", previous, current)
	}
}

func TestAuditConcurrentWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.audit.jsonl")
	const records = 16
	var group sync.WaitGroup
	failures := make(chan error, records)
	for range records {
		group.Go(func() {
			log := actionAudit{path: path, maxBytes: 64 * 1024}
			failures <- log.append(auditEvent{Version: 1, Event: "action.started", Timestamp: time.Now().UTC()})
		})
	}
	group.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	events, _ := readAuditEvents(t, path)
	if len(events) != records {
		t.Fatalf("lost records: %d out of %d", len(events), records)
	}
}
