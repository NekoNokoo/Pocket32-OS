//go:build windows

package bridge

import (
	"encoding/json"
	"math"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pocket32.local/pocket32/protocol"
)

func TestNativeWindowsProcessorIDsAvailableWithoutPDH(t *testing.T) {
	active, _, _ := getActiveProcessorCount.Call(allProcessorGroups)
	if bits.UintSize != 64 || active == 0 || active > maxLogicalCPUs {
		t.Skip("processor topology is outside the supported range")
	}
	metrics := make(map[string]Metric)
	addNativeWindowsCPUAvailability(metrics)
	if len(metrics) != int(active) {
		t.Fatalf("reported %d processor IDs, Windows has %d active", len(metrics), active)
	}
	for key, reading := range metrics {
		if !protocol.IsLogicalCPUSource(key) || reading.Status != "unavailable" || reading.Value != nil {
			t.Fatalf("invalid processor availability %s: %+v", key, reading)
		}
	}
}

func TestNativeWindowsMetrics(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	host, err := NewNativeHost("", 0)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	groups, _, _ := getActiveProcessorGroupCount.Call()
	first := host.Sample(now)
	if first.Mode != "windows" || (groups == 1 && first.Metrics["cpu.percent"].Status != "unavailable") || len(host.Catalog()) != 0 {
		t.Fatalf("incorrect initial native state: %+v", first)
	}
	ram := first.Metrics["ram.percent"]
	if ram.Status != "ok" || ram.Value == nil || *ram.Value < 0 || *ram.Value > 100 {
		t.Fatalf("Windows memory data missing: %+v", ram)
	}
	uptime := first.Metrics["system.uptime.min"]
	if uptime.Status != "ok" || uptime.Value == nil || *uptime.Value < 0 {
		t.Fatalf("Windows uptime missing: %+v", uptime)
	}
	time.Sleep(250 * time.Millisecond)
	snapshot := host.Sample(now.Add(time.Second)).Metrics
	cpu := snapshot["cpu.percent"]
	if groups == 1 && (cpu.Status != "ok" || cpu.Value == nil || *cpu.Value < 0 || *cpu.Value > 100) {
		t.Fatalf("Windows processor data missing: %+v", cpu)
	}
	if groups > 1 {
		processors := make(logicalCPUMetrics)
		for key, reading := range snapshot {
			if protocol.IsLogicalCPUSource(key) {
				processors[key] = metricValue{}
				if reading.Status == "ok" && reading.Value != nil {
					processors[key] = metricValue{*reading.Value, true}
				}
			}
		}
		expected := processors.systemUsage(activeWindowsCPUGroupSizes()).metric()
		if cpu.Status != expected.Status || (expected.Value == nil) != (cpu.Value == nil) ||
			(cpu.Value != nil && math.Abs(*cpu.Value-*expected.Value) > 1e-8) {
			t.Fatalf("expected complete system usage %+v, got %+v", expected, cpu)
		}
	}
}

func TestNativeWindowsLaunchesApprovedExecutableWithLiteralArguments(t *testing.T) {
	application, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "app output.txt")
	catalog := filepath.Join(t.TempDir(), "actions.json")
	writeActionFixture(t, catalog, windowsActionConfig{
		ID: "app.test", Label: "Test application", Kind: "application", Path: &application,
		Args: []string{"-test.run=^TestWindowsApplicationHelper$", "--", "pocket32-test", marker, "literal & argument"},
	})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	public, err := json.Marshal(host.Catalog())
	if err != nil || strings.Contains(string(public), "path") || strings.Contains(string(public), "args") {
		t.Fatalf("private application options leaked: %s, %v", public, err)
	}
	if _, err := host.Execute("unknown"); err == nil {
		t.Fatal("unknown action was accepted")
	}
	result, err := host.Execute("app.test")
	if err != nil || result.ID != "app.test" {
		t.Fatalf("launch failed: %+v, %v", result, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(marker); err == nil && string(data) == "literal & argument" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, err := os.ReadFile(marker)
	t.Fatalf("approved program did not receive literal arguments: %q, %v", data, err)
}

func TestWindowsApplicationHelper(t *testing.T) {
	for i, arg := range os.Args {
		if arg == "pocket32-test" && i+2 < len(os.Args) {
			if err := os.WriteFile(os.Args[i+1], []byte(os.Args[i+2]), 0600); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
}

func TestNativeWindowsRejectsMissingActionTarget(t *testing.T) {
	dir := t.TempDir()
	catalog := filepath.Join(dir, "actions.json")
	target := filepath.Join(dir, "missing.exe")
	writeActionFixture(t, catalog, windowsActionConfig{
		ID: "app.missing", Label: "Missing app", Kind: "application", Path: &target,
	})
	if _, err := NewNativeHost(catalog, 0); err == nil {
		t.Fatal("catalog accepted an action whose executable does not exist")
	}
}

func writeActionFixture(t *testing.T, catalog string, config ...windowsActionConfig) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"actions": config})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestNativeWindowsScriptHonorsProcessPolicy(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "local action.ps1")
	marker := filepath.Join(dir, "done.txt")
	if err := os.WriteFile(script, []byte(`Set-Content -LiteralPath (Join-Path $PSScriptRoot 'done.txt') -Value 'done' -NoNewline`), 0600); err != nil {
		t.Fatal(err)
	}
	catalog := filepath.Join(dir, "actions.json")
	scriptID := "script.local"
	delay := 1
	writeActionFixture(t, catalog, windowsActionConfig{
		ID: scriptID, Label: "Local script", Kind: "script", Path: &script,
	}, windowsActionConfig{
		ID: "sequence", Label: "Run sequence", Kind: "macro",
		Steps: []windowsMacroStep{{DelayMS: &delay}, {Action: &scriptID}},
	})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	public, err := json.Marshal(host.Catalog())
	if err != nil || string(public) != `[{"id":"script.local","label":"Local script","kind":"script"},{"id":"sequence","label":"Run sequence","kind":"macro"}]` {
		t.Fatalf("unexpected public catalog: %s, %v", public, err)
	}
	shell := host.(*windowsHost).powerShell
	for _, tc := range []struct {
		policy string
		runs   bool
	}{{"RemoteSigned", true}, {"Restricted", false}} {
		t.Run(tc.policy, func(t *testing.T) {
			t.Setenv("PSExecutionPolicyPreference", tc.policy)
			out, err := exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command", "Get-ExecutionPolicy").Output()
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(string(out)) != tc.policy {
				t.Skipf("local policy overrides the test process policy: %s", strings.TrimSpace(string(out)))
			}
			for _, id := range []string{scriptID, "sequence"} {
				if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				result, err := host.Execute(id)
				if (err == nil) != tc.runs || (tc.runs && result.ID != id) {
					t.Fatalf("action %s under %s: %+v, %v", id, tc.policy, result, err)
				}
				data, err := os.ReadFile(marker)
				if tc.runs && (err != nil || string(data) != "done") {
					t.Fatalf("approved script did not run: %q, %v", data, err)
				}
				if !tc.runs && !os.IsNotExist(err) {
					t.Fatalf("blocked script produced output: %q, %v", data, err)
				}
			}
		})
	}
}

func TestNativeWindowsRevalidatesMacroLeafBeforeEachLaunch(t *testing.T) {
	dir := t.TempDir()
	catalog := filepath.Join(dir, "actions.json")
	appID := "app.test"
	target := filepath.Join(dir, "target.exe")
	if err := os.WriteFile(target, nil, 0600); err != nil {
		t.Fatal(err)
	}
	writeActionFixture(t, catalog, windowsActionConfig{
		ID: "sequence", Label: "Run sequence", Kind: "macro", Steps: []windowsMacroStep{{Action: &appID}},
	}, windowsActionConfig{
		ID: appID, Label: "Test application", Kind: "application", Path: &target,
	})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Execute("sequence"); err == nil || !strings.Contains(err.Error(), "action target must be a regular file") {
		t.Fatalf("macro did not revalidate target: %v", err)
	}
}
