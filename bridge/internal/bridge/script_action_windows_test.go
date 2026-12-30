//go:build windows

package bridge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNativeWindowsScriptReceivesOptionsInItsOwnProcess(t *testing.T) {
	useWindowsTestScriptPolicy(t)
	const variable = "POCKET32_SCRIPT_TEST"
	t.Setenv(variable, "parent")
	dir := t.TempDir()
	working := filepath.Join(dir, "work folder")
	if err := os.Mkdir(working, 0700); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "local script.ps1")
	const body = `param([string]$Title, [string]$Output)
$ErrorActionPreference = 'Stop'
Set-Content -LiteralPath $Output -Value ($Title + '|' + $env:POCKET32_SCRIPT_TEST) -NoNewline
`
	if err := os.WriteFile(script, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	const marker = "script output.txt"
	catalog := filepath.Join(dir, "actions.json")
	writeActionFixture(t, catalog, windowsActionConfig{
		ID: "script.test", Label: "Options test", Kind: "script", Path: &script,
		Args: []string{"-Title", "A & B", "-Output", marker}, CWD: &working,
		Env: map[string]string{"pocket32_script_test": "child"},
	})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := host.Execute("script.test"); err != nil || result.ID != "script.test" {
		t.Fatalf("script failed: %+v (%v)", result, err)
	}
	output := filepath.Join(working, marker)
	if value, err := os.ReadFile(output); err != nil || string(value) != "A & B|child" {
		t.Fatalf("script options did not reach the child: %q (%v)", value, err)
	}
	if os.Getenv(variable) != "parent" {
		t.Fatal("script options changed the Bridge process environment")
	}
	if err := os.Remove(output); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(working); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Execute("script.test"); err == nil {
		t.Fatal("script accepted a working directory that disappeared since startup")
	}
}

func TestNativeWindowsScriptHonorsItsConfiguredTimeout(t *testing.T) {
	useWindowsTestScriptPolicy(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "slow.ps1")
	if err := os.WriteFile(script, []byte("Start-Sleep -Seconds 10\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	timeoutMS := uint32(2000)
	catalog := filepath.Join(dir, "actions.json")
	writeActionFixture(t, catalog, windowsActionConfig{ID: "script.slow", Label: "Slow script", Kind: "script", Path: &script, TimeoutMS: &timeoutMS})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Execute("script.slow"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected the configured script timeout, got %v", err)
	}
}

func TestNativeWindowsScriptPreviewCapturesBothStreamsAndExitCode(t *testing.T) {
	useWindowsTestScriptPolicy(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "result.ps1")
	const body = `
$out = [System.Text.Encoding]::UTF8.GetBytes('report ' + [char]0x0416)
[Console]::OpenStandardOutput().Write($out, 0, $out.Length)
[Console]::Error.WriteLine('diagnostic')
exit 7
`
	if err := os.WriteFile(script, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	catalog := filepath.Join(dir, "actions.json")
	writeActionFixture(t, catalog, windowsActionConfig{ID: "script.test", Label: "Report test", Kind: "script", Path: &script})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	var report scriptReport
	_, err = host.(scriptPreviewHost).executeScriptPreview(context.Background(), "script.test", &report)
	if err == nil || report.ExitCode == nil || *report.ExitCode != 7 || report.Truncated ||
		strings.TrimSpace(report.Stdout) != "report Ж" || strings.TrimSpace(report.Stderr) != "diagnostic" {
		t.Fatalf("unexpected captured result: %+v (%v)", report, err)
	}
}

func TestNativeWindowsPythonScriptPreviewUsesRegisteredInterpreter(t *testing.T) {
	interpreter := os.Getenv("POCKET32_TEST_PYTHON_EXE")
	if interpreter == "" {
		t.Skip("set POCKET32_TEST_PYTHON_EXE to an installed python.exe")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "проверка Python.py")
	const body = `import sys
print("отчёт: " + "|".join(sys.argv[1:]))
print("диагностика", file=sys.stderr)
sys.exit(7)
`
	if err := os.WriteFile(script, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	catalog := filepath.Join(dir, "actions.json")
	action := WindowsFileAction{
		ID: "script.python", Label: "Python report", Kind: "script", Path: script,
		Interpreter: &interpreter, Args: []string{"A & B", "-file", "отчёт.txt"},
	}
	if err := RegisterWindowsFileAction(catalog, action); err != nil {
		t.Fatal(err)
	}
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	var report scriptReport
	_, err = host.(scriptPreviewHost).executeScriptPreview(context.Background(), action.ID, &report)
	if err == nil || report.ExitCode == nil || *report.ExitCode != 7 || report.Truncated ||
		strings.TrimSpace(report.Stdout) != "отчёт: A & B|-file|отчёт.txt" || strings.TrimSpace(report.Stderr) != "диагностика" {
		t.Fatalf("unexpected Python report: %+v (%v)", report, err)
	}
}

func TestNativeWindowsBatchPreviewPassesArgumentsLiterally(t *testing.T) {
	for _, extension := range []string{".bat", ".CMD"} {
		t.Run(extension, func(t *testing.T) {
			dir := t.TempDir()
			script := filepath.Join(dir, "report & %TITLE%"+extension)
			body := "@echo off\r\necho %1\r\necho %2\r\necho %3\r\necho %4\r\necho diagnostic 1>&2\r\nexit /b 7\r\n"
			if err := os.WriteFile(script, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			catalog := filepath.Join(dir, "actions.json")
			writeActionFixture(t, catalog, windowsActionConfig{
				ID: "script.batch", Label: "Batch report", Kind: "script", Path: &script,
				Args: []string{"A & B", "%TITLE%", "x!", ""},
				Env:  map[string]string{"TITLE": "different", "pocket32_batch_1": "shadow"},
			})
			host, err := NewNativeHost(catalog, 0)
			if err != nil {
				t.Fatal(err)
			}
			var report scriptReport
			_, err = host.(scriptPreviewHost).executeScriptPreview(context.Background(), "script.batch", &report)
			const want = "\"A & B\"\n\"%TITLE%\"\n\"x!\"\n\"\""
			output := strings.ReplaceAll(strings.TrimSpace(report.Stdout), "\r\n", "\n")
			if err == nil || report.ExitCode == nil || *report.ExitCode != 7 || report.Truncated ||
				output != want || strings.TrimSpace(report.Stderr) != "diagnostic" {
				t.Fatalf("unexpected batch report: %+v (%v)", report, err)
			}
		})
	}
}

func TestNativeWindowsScriptPreviewCancellationStopsThePowerShellProcess(t *testing.T) {
	useWindowsTestScriptPolicy(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "cancel.ps1")
	const body = `
$ErrorActionPreference = 'Stop'
[Console]::Out.WriteLine('running')
Set-Content -LiteralPath (Join-Path $PSScriptRoot 'ready.txt') -Value 'ready'
Start-Sleep -Seconds 20
`
	if err := os.WriteFile(script, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	catalog := filepath.Join(dir, "actions.json")
	writeActionFixture(t, catalog, windowsActionConfig{ID: "script.test", Label: "Cancellation test", Kind: "script", Path: &script})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var report scriptReport
	done := make(chan error, 1)
	go func() {
		_, err := host.(scriptPreviewHost).executeScriptPreview(ctx, "script.test", &report)
		done <- err
	}()
	ready := filepath.Join(dir, "ready.txt")
	for deadline := time.Now().Add(5 * time.Second); ; {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("PowerShell did not signal startup")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || report.ExitCode != nil || strings.TrimSpace(report.Stdout) != "running" {
			t.Fatalf("unexpected cancelled script report: %+v (%v)", report, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("PowerShell did not stop after cancellation")
	}
}

func useWindowsTestScriptPolicy(t *testing.T) {
	t.Helper()
	t.Setenv("PSExecutionPolicyPreference", "RemoteSigned")
	shell, err := systemPowerShell()
	if err != nil {
		t.Fatal(err)
	}
	value, err := exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command", "Get-ExecutionPolicy").Output()
	if err != nil {
		t.Fatal(err)
	}
	if policy := strings.TrimSpace(string(value)); policy != "RemoteSigned" {
		t.Skipf("local policy overrides the test process policy: %s", policy)
	}
}
