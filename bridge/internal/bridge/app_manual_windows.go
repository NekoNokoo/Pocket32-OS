package bridge

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"pocket32.local/pocket32/bridge/internal/language"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// OPENFILENAMEW, including the reserved fields required by the Explorer dialog.
type appOpenFileName struct {
	size                           uint32
	owner, instance                uintptr
	filter, customFilter           *uint16
	customMax, filterIndex         uint32
	file                           *uint16
	maxFile                        uint32
	fileTitle                      *uint16
	maxTitle                       uint32
	initialDir, title              *uint16
	flags                          uint32
	offset, extension              uint16
	defaultExt                     *uint16
	data, hook, template, reserved uintptr
	reservedValue, flagsEx         uint32
}

func (h *windowsHost) pickApp() (string, error) {
	return pickWindowsFile(language.T("Pocket32 — Выберите приложение"), language.T("Программы и ярлыки (*.exe, *.lnk)")+"\x00*.exe;*.lnk")
}
func pickWindowsFile(caption, pattern string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	common := windows.NewLazySystemDLL("comdlg32.dll")
	filter := utf16.Encode([]rune(pattern + "\x00\x00"))
	title, _ := windows.UTF16PtrFromString(caption)
	var path [windows.MAX_PATH]uint16
	// OFN_EXPLORER | FILEMUSTEXIST | PATHMUSTEXIST | NOCHANGEDIR |
	// HIDEREADONLY | NODEREFERENCELINKS | DONTADDTORECENT.
	dialog := appOpenFileName{filter: &filter[0], filterIndex: 1, file: &path[0], maxFile: uint32(len(path)), title: title, flags: 0x80000 | 0x1000 | 0x800 | 8 | 4 | 0x100000 | 0x2000000}
	dialog.size = uint32(unsafe.Sizeof(dialog))
	ok, _, _ := common.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&dialog)))
	if ok == 0 {
		code, _, _ := common.NewProc("CommDlgExtendedError").Call()
		if code != 0 {
			return "", errAppChanged
		}
		return "", nil
	}
	return windows.UTF16ToString(path[:]), nil
}

func appProductName(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 || size > 4<<20 {
		return ""
	}
	data := make([]byte, size)
	block := unsafe.Pointer(&data[0])
	if windows.GetFileVersionInfo(path, 0, size, block) != nil {
		return ""
	}
	var pairs *[2]uint16
	var n uint32
	if windows.VerQueryValue(block, `\VarFileInfo\Translation`, unsafe.Pointer(&pairs), &n) != nil || pairs == nil || n < 4 || n > size {
		return ""
	}
	for _, pair := range unsafe.Slice(pairs, n/4) {
		key := fmt.Sprintf(`\StringFileInfo\%04x%04x\ProductName`, pair[0], pair[1])
		var text *uint16
		if windows.VerQueryValue(block, key, unsafe.Pointer(&text), &n) == nil && text != nil && n > 0 && n <= size/2 {
			if name := applicationText(windows.UTF16ToString(unsafe.Slice(text, n)), 60); name != "" {
				return name
			}
		}
	}
	return ""
}

// Load IPersistFile read-only, then read IShellLinkW. Never invoke Resolve
// (which can search the network), the shell verb, or a shortcut itself.
func readAppShortcut(path string) (appGrant, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
		return appGrant{}, err
	}
	defer windows.CoUninitialize()
	clsid, _ := windows.GUIDFromString("{00021401-0000-0000-C000-000000000046}")
	iid, _ := windows.GUIDFromString("{000214F9-0000-0000-C000-000000000046}")
	persistIID, _ := windows.GUIDFromString("{0000010b-0000-0000-C000-000000000046}")
	type unknown struct{ query, addRef, release uintptr }
	type shellLink struct {
		unknown
		getPath, getID, setID, getDescription, setDescription, getDir, setDir, getArgs uintptr
	}
	type persistFile struct {
		unknown
		classID, isDirty, load uintptr
	}
	var link *struct{ vt *shellLink }
	var file *struct{ vt *persistFile }
	create := windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&link)))
	if hr != 0 {
		return appGrant{}, errAppChanged
	}
	self := uintptr(unsafe.Pointer(link))
	defer syscall.SyscallN(link.vt.release, self)
	hr, _, _ = syscall.SyscallN(link.vt.query, self, uintptr(unsafe.Pointer(&persistIID)), uintptr(unsafe.Pointer(&file)))
	if hr != 0 {
		return appGrant{}, errAppChanged
	}
	stream := uintptr(unsafe.Pointer(file))
	defer syscall.SyscallN(file.vt.release, stream)
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return appGrant{}, err
	}
	hr, _, _ = syscall.SyscallN(file.vt.load, stream, uintptr(unsafe.Pointer(ptr)), 0)
	if hr != 0 {
		return appGrant{}, errAppChanged
	}
	var target, dir [windows.MAX_PATH + 1]uint16
	var args [32768]uint16
	hr, _, _ = syscall.SyscallN(link.vt.getPath, self, uintptr(unsafe.Pointer(&target[0])), uintptr(len(target)), 0, 0)
	if hr != 0 {
		return appGrant{}, errAppChanged
	}
	hr, _, _ = syscall.SyscallN(link.vt.getDir, self, uintptr(unsafe.Pointer(&dir[0])), uintptr(len(dir)))
	if int32(hr) < 0 {
		return appGrant{}, errAppChanged
	}
	hr, _, _ = syscall.SyscallN(link.vt.getArgs, self, uintptr(unsafe.Pointer(&args[0])), uintptr(len(args)))
	if int32(hr) < 0 {
		return appGrant{}, errAppChanged
	}
	argv, err := windows.DecomposeCommandLine("app " + windows.UTF16ToString(args[:]))
	if err != nil || len(argv) == 0 {
		return appGrant{}, errAppChanged
	}
	return appGrant{appTarget: appTarget{Path: windows.UTF16ToString(target[:])}, Shortcut: path, WorkingDir: windows.UTF16ToString(dir[:]), Args: argv[1:]}, nil
}

func openAppShortcut(path string) (*os.File, appGrant, error) {
	target, err := resolveWindowsTarget(path, "link")
	if err != nil || !strings.EqualFold(path, target) {
		return nil, appGrant{}, errAppChanged
	}
	file, digest, err := openWindowsLinkForReading(target)
	if err != nil {
		return nil, appGrant{}, errAppChanged
	}
	a, err := readAppShortcut(target)
	if err != nil {
		file.Close()
		return nil, appGrant{}, errAppChanged
	}
	a.LinkDigest = hex.EncodeToString(digest[:])
	return file, a, nil
}

func (h *windowsHost) inspectApp(path string) (appGrant, error) {
	a := appGrant{appTarget: appTarget{Path: path}}
	if validActionTarget(path, "link") {
		file, link, err := openAppShortcut(path)
		if err != nil {
			return appGrant{}, errLinkUnavailable
		}
		defer file.Close()
		a = link
	}
	file, digest, err := guardedApp(a.Path)
	if err != nil {
		return appGrant{}, err
	}
	defer file.Close()
	a.Signer = verifiedAppSigner(file)
	a.Digest = digest
	a.Label = appProductName(a.Path)
	if a.Label == "" {
		a.Label = applicationText(strings.TrimSuffix(filepath.Base(a.Path), filepath.Ext(a.Path)), 60)
	}
	return a, nil
}

func (h *windowsHost) validAppDir(path string) bool {
	if !validWindowsActionPath(path) || !localWindowsDrive(path) {
		return false
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil || !strings.EqualFold(target, path) {
		return false
	}
	info, err := os.Stat(target)
	return err == nil && info.IsDir()
}
