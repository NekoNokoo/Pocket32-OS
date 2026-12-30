package bridge

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Re-enter this test binary to verify real CreateProcess argument quoting and cwd.
func TestManualWindowsStart(t *testing.T) {
	if len(os.Args) >= 4 && os.Args[2] == "--" {
		cwd, _ := os.Getwd()
		if err := os.WriteFile(os.Args[3], []byte(cwd+"\n"+strings.Join(os.Args[4:], "\n")), 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := filepath.Join(t.TempDir(), "Мои игры")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	exe = filepath.Join(dir, "Моя игра.exe")
	if err := os.WriteFile(exe, data, 0700); err != nil {
		t.Fatal(err)
	}
	h := &windowsHost{}
	a, err := h.inspectApp(exe)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"args.txt", "repeat.txt"} {
		out := filepath.Join(dir, name)
		a.WorkingDir = dir
		a.Args = []string{"-test.run=^TestManualWindowsStart$", "--", out, "два слова", "& echo", `"тест"`}
		if _, err := h.runApplication(a); err != nil {
			t.Fatal(err)
		}
		limit := time.Now().Add(10 * time.Second)
		for {
			if time.Now().After(limit) {
				t.Fatal("wrong arguments or working directory", name)
			}
			data, err := os.ReadFile(out)
			if err == nil && strings.EqualFold(string(data), dir+"\nдва слова\n& echo\n\"тест\"") {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}
func TestWindowsManualMetadataAndShortcut(t *testing.T) {
	h := &windowsHost{}
	exe := filepath.Join(os.Getenv("SystemRoot"), "explorer.exe")
	a, err := h.inspectApp(exe)
	if err != nil || a.Label == "" {
		t.Fatalf("metadata: %v", err)
	}
	icon, err := h.appIcon(a)
	// CrossOver supplies a minimal Explorer without icon resources.
	if err != nil {
		a, err = h.inspectApp(filepath.Join(os.Getenv("SystemRoot"), "system32", "notepad.exe"))
		if err != nil {
			t.Fatal(err)
		}
		icon, err = h.appIcon(a)
	}
	if err != nil || icon.Width != 32 || icon.Bits == "" {
		t.Fatalf("icon: %v", err)
	}
	a.Manual = true
	if _, err := h.appIcon(a); err == nil {
		t.Fatal("skipped icon imported")
	}
	link := filepath.Join(t.TempDir(), "Игра.lnk")
	if err := os.WriteFile(link, []byte("fake"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.inspectApp(link); err == nil {
		t.Fatal("invalid shortcut accepted")
	}
}

// Make a real .lnk without requiring PowerShell in the test environment.
func createTestAppShortcut(t *testing.T, path, target string) {
	t.Helper()
	writeTestAppShortcut(t, path, target, `--test "two words"`, "")
}
func writeTestAppShortcut(t *testing.T, path, target, args, description string) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	clsid, _ := windows.GUIDFromString("{00021401-0000-0000-C000-000000000046}")
	iid, _ := windows.GUIDFromString("{000214F9-0000-0000-C000-000000000046}")
	persistIID, _ := windows.GUIDFromString("{0000010b-0000-0000-C000-000000000046}")
	var obj *struct{ vt *[21]uintptr }
	var file *struct{ vt *[7]uintptr }
	create := windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&obj)))
	if hr != 0 {
		t.Fatalf("create %#x", hr)
	}
	self := uintptr(unsafe.Pointer(obj))
	defer syscall.SyscallN(obj.vt[2], self)
	hr, _, _ = syscall.SyscallN(obj.vt[0], self, uintptr(unsafe.Pointer(&persistIID)), uintptr(unsafe.Pointer(&file)))
	if hr != 0 {
		t.Fatalf("query %#x", hr)
	}
	stream := uintptr(unsafe.Pointer(file))
	defer syscall.SyscallN(file.vt[2], stream)
	for index, value := range map[int]string{20: target, 9: filepath.Dir(path), 11: args, 7: description} {
		ptr, _ := windows.UTF16PtrFromString(value)
		hr, _, _ = syscall.SyscallN(obj.vt[index], self, uintptr(unsafe.Pointer(ptr)))
		if hr != 0 {
			t.Fatalf("setter %d: %#x", index, hr)
		}
	}
	ptr, _ := windows.UTF16PtrFromString(path)
	hr, _, _ = syscall.SyscallN(file.vt[6], stream, uintptr(unsafe.Pointer(ptr)), 1)
	if hr != 0 {
		t.Fatalf("save %#x", hr)
	}
}
func TestManualWindowsLink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Мой ярлык.lnk")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	createTestAppShortcut(t, path, exe)
	h := &windowsHost{}
	a, err := h.inspectApp(path)
	if err != nil || !strings.EqualFold(a.Path, exe) || len(a.Args) != 2 || a.Args[1] != "two words" || !strings.EqualFold(a.WorkingDir, dir) || !validDigest(a.LinkDigest) {
		t.Fatalf("shortcut: %+v %v", a, err)
	}
	createTestAppShortcut(t, path, filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"))
	if _, err := h.runApplication(a); err != errLinkTarget {
		t.Fatal("did not block a modified shortcut")
	}
}

func TestAppUpdateWindows(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Game.exe")
	if err := os.WriteFile(path, []byte("unsigned"), 0600); err != nil {
		t.Fatal(err)
	}
	h := &windowsHost{}
	a, err := h.inspectApp(path)
	if err != nil || a.Signer != "" {
		t.Fatal("unsigned must not enroll", err)
	}
	ptr, _ := windows.UTF16PtrFromString(path)
	lock, err := windows.CreateFile(ptr, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(120 * time.Millisecond); windows.CloseHandle(lock) }()
	f, hash, err := guardedApp(path)
	if err != nil || hash != a.Digest {
		t.Fatal("short lock should be retried", err)
	}
	f.Close()
	if err := os.WriteFile(path, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.runApplication(a); err != errBinaryChanged {
		t.Fatalf("expected changed file: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := h.runApplication(a); err != errBinaryMissing {
		t.Fatalf("expected missing file: %v", err)
	}
}

// This fixture is inspected only. A matching key must still be verified by Windows.
func TestAppUpdateSignedFixture(t *testing.T) {
	path := os.Getenv("POCKET32_SIGNED_TEST_EXE")
	if path == "" {
		t.Skip("requires a trusted Authenticode test file")
	}
	h := &windowsHost{}
	a, err := h.inspectApp(path)
	if err != nil || !validDigest(a.Signer) {
		t.Fatal("WinTrust did not verify the reference signature", err)
	}
	a.Digest = strings.Repeat("a", 64)
	file, err := approvedBinary(a)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	a.Signer = strings.Repeat("b", 64)
	if _, err := approvedBinary(a); err != errSignerChanged {
		t.Fatal("wrong key accepted", err)
	}
}

func TestManualWindowsLinkMetadata(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "Launcher.lnk")
	output := filepath.Join(dir, "ran.txt")
	args := windows.ComposeCommandLine([]string{"-test.run=^TestManualWindowsStart$", "--", output, "OK"})
	writeTestAppShortcut(t, link, exe, args, "before")
	h := &windowsHost{}
	a, err := h.inspectApp(link)
	if err != nil {
		t.Fatal(err)
	}
	writeTestAppShortcut(t, link, exe, args, "after")
	b, err := h.inspectApp(link)
	if err != nil || b.LinkDigest == a.LinkDigest {
		t.Fatal("expected updated link metadata", err)
	}
	if _, err := h.runApplication(a); err != nil {
		t.Fatalf("metadata-only change blocked: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(output)
		if err == nil && strings.EqualFold(string(data), dir+"\nOK") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("approved command did not run")
		}
		time.Sleep(50 * time.Millisecond)
	}
	writeTestAppShortcut(t, link, exe, args+" --changed", "after")
	if _, err := h.runApplication(a); err == nil {
		t.Fatal("changed arguments accepted")
	}
}
