package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const studioFixtureOutput = "POCKET32_TEST_STUDIO_OUTPUT"

func TestMain(m *testing.M) {
	if output := os.Getenv(studioFixtureOutput); output != "" {
		pending := output + ".writing"
		err := os.WriteFile(pending, []byte(strings.Join(os.Args[1:], "\n")), 0600)
		if err == nil {
			err = os.Rename(pending, output)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func TestPortableWindowsTrayReopensStudioOnlyForPocket32(t *testing.T) {
	archiveBridge := os.Getenv("POCKET32_BRIDGE_EXE")
	if archiveBridge == "" {
		t.Skip("set POCKET32_BRIDGE_EXE to the Bridge from the extracted portable ZIP")
	}
	dir := t.TempDir()
	t.Setenv("APPDATA", filepath.Join(dir, "Windows user config"))
	bridge := filepath.Join(dir, "Pocket32-Bridge-win64.exe")
	copyTrayFixture(t, archiveBridge, bridge)
	launcher, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	copyTrayFixture(t, launcher, filepath.Join(dir, "Pocket32-Studio.exe"))
	output := filepath.Join(dir, "studio arguments.txt")
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	portArg := fmt.Sprint(port)
	profile := filepath.Join(dir, "profile.json")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	runShortcut := func() ([]byte, error) {
		cmd := exec.CommandContext(ctx, bridge, "--tray", "--open", "--port", portArg, "--profile", profile)
		cmd.Env = append(os.Environ(), studioFixtureOutput+"="+output)
		return cmd.CombinedOutput()
	}

	log, err := runShortcut()
	if err == nil || !strings.Contains(string(log), "listen tcp4") || !strings.Contains(string(log), portArg) {
		t.Fatalf("expected an explicit listen error on the occupied port: %v\n%s", err, log)
	}
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("launched Studio without the Pocket32 tray marker: %v", err)
	}

	dispose, err := registerTrayInstance(port)
	if err != nil {
		t.Fatal(err)
	}
	defer dispose()
	if log, err := runShortcut(); err != nil {
		t.Fatalf("repeat launch failed: %v\n%s", err, log)
	}
	for {
		data, err := os.ReadFile(output)
		if err == nil {
			if string(data) != "--port\n"+portArg {
				t.Fatalf("Studio got the wrong Bridge address: %q", data)
			}
			return
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal("Studio was not launched after activating the running tray instance")
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func copyTrayFixture(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(dst, src)
	if closeErr := dst.Close(); err != nil || closeErr != nil {
		t.Fatal(errors.Join(err, closeErr))
	}
}
