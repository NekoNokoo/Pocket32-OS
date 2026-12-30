//go:build windows

package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeWindowsOpenResolvesDocumentAndFolder(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Локальная инструкция.txt")
	if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, dir + `\`} {
		target, err := resolveWindowsOpenPath(path)
		if err != nil {
			t.Fatal(err)
		}
		result, err := executeWindowsOpen(context.Background(), windowsActionConfig{ID: "open.test", Kind: "open", Path: &target}, func(value string) error {
			if !strings.EqualFold(value, target) {
				t.Fatalf("unexpected Shell path %q, want %q", value, target)
			}
			return nil
		})
		if err != nil || result.ID != "open.test" {
			t.Fatalf("unexpected result %+v (%v)", result, err)
		}
	}
	for _, name := range []string{"script.cmd", "shortcut.lnk", "archive.url"} {
		blocked := filepath.Join(dir, name)
		if err := os.WriteFile(blocked, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := resolveWindowsOpenPath(blocked); err == nil {
			t.Fatalf("accepted executable or shortcut extension in %q", name)
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := executeWindowsOpen(context.Background(), windowsActionConfig{ID: "open.test", Kind: "open", Path: &file}, func(string) error {
		t.Fatal("Shell dispatch called after the target was removed")
		return nil
	}); err == nil {
		t.Fatal("accepted removed target")
	}
}

func TestNativeWindowsOpenURLDispatchPropagatesErrorAndCancellation(t *testing.T) {
	address := "https://example.com/manual?section=1#a"
	action := windowsActionConfig{ID: "open.site", Kind: "open", URL: &address}
	dispatchErr := errors.New("test Shell failure")
	if _, err := executeWindowsOpen(context.Background(), action, func(target string) error {
		if target != address {
			t.Fatalf("unexpected URL %q", target)
		}
		return dispatchErr
	}); !errors.Is(err, dispatchErr) {
		t.Fatalf("expected Shell dispatch error, got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := executeWindowsOpen(ctx, action, func(string) error {
		t.Fatal("Shell dispatch called after cancellation")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
