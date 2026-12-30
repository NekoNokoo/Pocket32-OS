//go:build windows

package bridge

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestNativeWindowsLinkRefusesModificationAndHoldsTheFileDuringLaunch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Локальный ярлык.lnk")
	data := windowsLinkHeaderFixture()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	link, err := pinWindowsLink(path)
	if err != nil {
		t.Fatal(err)
	}
	result, err := executeWindowsLink(context.Background(), "link.test", link, func(target string) error {
		if target != link.path {
			t.Fatalf("unexpected shortcut path %q", target)
		}
		if err := os.WriteFile(target, data, 0600); err == nil {
			t.Fatal("shortcut can be written while its approved contents are in use")
		}
		return nil
	})
	if err != nil || result.ID != "link.test" {
		t.Fatalf("expected the approved launch, got %+v (%v)", result, err)
	}
	data[30] = 1
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := executeWindowsLink(context.Background(), "link.test", link, func(string) error {
		t.Fatal("modified shortcut dispatched to Shell")
		return nil
	}); err == nil {
		t.Fatal("accepted a modified shortcut")
	}
}

func TestNativeWindowsLaunchesApprovedShortcutWithStoredArgumentsAndDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Тестовый ярлык.lnk")
	application, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	shell, err := systemPowerShell()
	if err != nil {
		t.Fatal(err)
	}
	const marker = "link output.txt"
	const payload = "literal & shortcut argument"
	args := []string{"-test.run=^TestWindowsApplicationHelper$", "--", "pocket32-test", marker, payload}
	for i, arg := range args {
		args[i] = syscall.EscapeArg(arg)
	}
	const createLink = `
$ErrorActionPreference = 'Stop'
$shell = New-Object -ComObject WScript.Shell
$link = $shell.CreateShortcut($env:POCKET32_TEST_LINK)
$link.TargetPath = $env:POCKET32_TEST_TARGET
$link.Arguments = $env:POCKET32_TEST_ARGUMENTS
$link.WorkingDirectory = $env:POCKET32_TEST_DIRECTORY
$link.Save()
`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", createLink)
	cmd.Env = append(os.Environ(), "POCKET32_TEST_LINK="+path, "POCKET32_TEST_TARGET="+application,
		"POCKET32_TEST_ARGUMENTS="+strings.Join(args, " "), "POCKET32_TEST_DIRECTORY="+dir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create test shortcut: %v (%s)", err, output)
	}
	catalog := filepath.Join(dir, "actions.json")
	writeActionFixture(t, catalog, windowsActionConfig{ID: "link.test", Label: "Local test shortcut", Kind: "link", Path: &path})
	host, err := NewNativeHost(catalog, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := host.Execute("link.test"); err != nil || result.ID != "link.test" {
		t.Fatalf("shortcut launch failed: %+v (%v)", result, err)
	}
	outputPath := filepath.Join(dir, marker)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(outputPath); err == nil && string(data) == payload {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, err := os.ReadFile(outputPath)
	t.Fatalf("shortcut did not preserve its argument or working directory: %q (%v)", data, err)
}
