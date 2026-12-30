//go:build windows

package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"pocket32.local/pocket32/bridge/internal/language"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"pocket32.local/pocket32/bridge/internal/windowsshell"
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	getSystemTimes               = kernel32.NewProc("GetSystemTimes")
	getActiveProcessorGroupCount = kernel32.NewProc("GetActiveProcessorGroupCount")
	globalMemoryStatusEx         = kernel32.NewProc("GlobalMemoryStatusEx")
	getSystemDirectory           = kernel32.NewProc("GetSystemDirectoryW")
	getDriveType                 = kernel32.NewProc("GetDriveTypeW")
)

type windowsHost struct {
	media           windowsMedia
	sampler         windowsMetricSampler
	monitor         atomic.Pointer[hardwareMonitor]
	applications    windowsApplicationCache
	actions         map[string]windowsActionConfig
	links           map[string]windowsLink
	catalog         []ActionInfo
	powerShell      string
	commandPrompt   string
	sendMediaInput  func([]windowsInput) uint32
	shortcutKeyHeld func(uint16) bool
	inputMu         sync.Mutex
}

func NewNativeHost(catalogPath string, monitorPort uint16) (HostAdapter, error) {
	optional := catalogPath == ""
	if optional {
		var err error
		catalogPath, err = DefaultWindowsActionCatalogPath()
		if err != nil {
			return nil, err
		}
	}
	entries, err := loadWindowsActions(catalogPath, optional)
	if err != nil {
		return nil, err
	}
	host := &windowsHost{
		sampler: windowsMetricSampler{cpu: readSystemTimes, ram: readPhysicalMemory, disk: readWindowsSystemVolume, frequency: readWindowsCPUFrequency},
		actions: make(map[string]windowsActionConfig, len(entries)),
		links:   make(map[string]windowsLink),
		catalog: make([]ActionInfo, 0, len(entries)),
	}
	host.setSensors(monitorPort)
	host.sendMediaInput, err = loadWindowsMediaSender()
	if err != nil {
		return nil, fmt.Errorf("initialize Windows keyboard input: %w", err)
	}
	host.shortcutKeyHeld, err = loadWindowsShortcutState()
	if err != nil {
		return nil, fmt.Errorf("initialize Windows keyboard state: %w", err)
	}
	for _, entry := range entries {
		switch entry.Kind {
		case "link":
			link, err := pinWindowsLink(*entry.Path)
			if err != nil {
				return nil, fmt.Errorf("action %s: %w", entry.ID, err)
			}
			host.links[entry.ID] = link
		case "open":
			if entry.Path != nil {
				target, err := resolveWindowsOpenPath(*entry.Path)
				if err != nil {
					return nil, fmt.Errorf("action %s: %w", entry.ID, err)
				}
				entry.Path = &target
			}
		case "application", "script":
			target, err := resolveWindowsTarget(*entry.Path, entry.Kind)
			if err != nil {
				return nil, fmt.Errorf("action %s: %w", entry.ID, err)
			}
			entry.Path = &target
			if entry.Kind == "script" {
				if entry.CWD != nil {
					directory, err := resolveWindowsScriptDirectory(*entry.CWD)
					if err != nil {
						return nil, fmt.Errorf("action %s working directory: %w", entry.ID, err)
					}
					entry.CWD = &directory
				}
				if entry.Interpreter != nil {
					interpreter, err := resolveWindowsPythonInterpreter(*entry.Interpreter)
					if err != nil {
						return nil, fmt.Errorf("action %s interpreter: %w", entry.ID, err)
					}
					entry.Interpreter = &interpreter
				} else if isWindowsBatchScript(target) {
					if err := validateWindowsBatchArguments(target, entry.Args); err != nil {
						return nil, fmt.Errorf("action %s: %w", entry.ID, err)
					}
					if host.commandPrompt == "" {
						host.commandPrompt, err = systemScriptProgram("cmd.exe")
						if err != nil {
							return nil, err
						}
					}
				} else if host.powerShell == "" {
					host.powerShell, err = systemPowerShell()
					if err != nil {
						return nil, err
					}
				}
			}
		}
		host.actions[entry.ID] = entry
		host.catalog = append(host.catalog, ActionInfo{entry.ID, entry.Label, entry.Kind})
	}
	host.media.actions = installMediaActions(host.actions)
	return host, nil
}

func (*windowsHost) Mode() string { return "windows" }

func (h *windowsHost) Sample(now time.Time) Telemetry {
	metrics := h.sampler.sample(now)
	processors := nativeLogicalCPU.sample(now)
	if len(processors) == 0 {
		addNativeWindowsCPUAvailability(metrics)
	} else {
		processors.addMetrics(metrics)
		if metrics["cpu.percent"].Status != "ok" {
			metrics["cpu.percent"] = processors.systemUsage(activeWindowsCPUGroupSizes()).metric()
		}
	}
	graphics := nativeWindowsGraphics.sample(now)
	metrics["gpu.percent"] = graphics.usage.metric()
	metrics["gpu.vram.percent"] = graphics.vram.metric()
	nativeWindowsDisk.sample(now).addMetrics(metrics)
	nativeWindowsNetwork.sample(now).addMetrics(metrics)
	sampleWindowsSystem().addMetrics(metrics)
	h.monitor.Load().sample(now).addMetrics(metrics)
	return Telemetry{h.Mode(), metrics}
}

func (h *windowsHost) Catalog() []ActionInfo { return slices.Clone(h.catalog) }

func (h *windowsHost) Allows(id string) bool {
	_, allowed := h.actions[id]
	return allowed
}

func (h *windowsHost) Execute(id string) (ActionResult, error) {
	return executeWindowsAction(h.actions, id, h.executeLeaf)
}

func (h *windowsHost) ExecuteContext(ctx context.Context, id string) (ActionResult, error) {
	action, ok := h.actions[id]
	if !ok || !macroLeafKind(action.Kind) {
		return ActionResult{}, errors.New("action is unavailable")
	}
	return h.executeLeaf(ctx, action)
}

func (h *windowsHost) executeLeaf(ctx context.Context, action windowsActionConfig) (ActionResult, error) {
	return h.executeLeafWithScriptReport(ctx, action, nil)
}

func (h *windowsHost) executeScriptPreview(ctx context.Context, id string, report *scriptReport) (ActionResult, error) {
	action, ok := h.actions[id]
	if !ok || action.Kind != "script" {
		return ActionResult{}, errors.New("script is unavailable")
	}
	return h.executeLeafWithScriptReport(ctx, action, report)
}

func (h *windowsHost) executeLeafWithScriptReport(ctx context.Context, action windowsActionConfig, report *scriptReport) (ActionResult, error) {
	if action.Kind == "link" {
		return executeWindowsLink(ctx, action.ID, h.links[action.ID], windowsshell.Open)
	}
	if action.Kind == "open" {
		return executeWindowsOpen(ctx, action, windowsshell.Open)
	}
	if action.Kind == "media" {
		if err := ctx.Err(); err != nil {
			return ActionResult{}, err
		}
		h.inputMu.Lock()
		defer h.inputMu.Unlock()
		if err := ctx.Err(); err != nil {
			return ActionResult{}, err
		}
		var err error
		if action.ID == "media."+*action.Command && slices.ContainsFunc(h.media.actions, func(entry ActionInfo) bool { return entry.ID == action.ID }) {
			err = h.runMedia(ctx, *action.Command)
		} else {
			err = dispatchWindowsMedia(*action.Command, h.sendMediaInput)
		}
		if err != nil {
			return ActionResult{}, err
		}
		return ActionResult{action.ID, language.T("Медиакоманда отправлена")}, nil
	}
	target, err := resolveWindowsTarget(*action.Path, action.Kind)
	if ctx.Err() != nil {
		return ActionResult{}, ctx.Err()
	}
	if err != nil {
		return ActionResult{}, err
	}
	if !strings.EqualFold(target, *action.Path) {
		return ActionResult{}, errors.New("action target has changed since startup")
	}
	if action.Kind == "application" {
		cmd := exec.Command(target, action.Args...)
		cmd.Dir = filepath.Dir(target)
		if err := cmd.Start(); err != nil {
			return ActionResult{}, err
		}
		// A GUI application owns its lifetime after launch.
		cmd.Process.Release()
		return ActionResult{action.ID, language.T("Приложение запущено")}, nil
	}

	program := h.powerShell
	if action.Interpreter != nil {
		program, err = resolveWindowsPythonInterpreter(*action.Interpreter)
		if err != nil {
			return ActionResult{}, err
		}
		if !strings.EqualFold(program, *action.Interpreter) {
			return ActionResult{}, errors.New("Python interpreter has changed since startup")
		}
	} else if isWindowsBatchScript(target) {
		program = h.commandPrompt
	}
	return executeWindowsScript(ctx, program, target, action, report)
}

func resolveWindowsTarget(path, kind string) (string, error) {
	if !localWindowsDrive(path) {
		return "", errors.New("action target must be on a local drive")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if !validActionTarget(resolved, kind) || !localWindowsDrive(resolved) {
		return "", errors.New("action target resolves outside the allowed file and drive types")
	}
	if kind == "script" && (isPythonScript(path) != isPythonScript(resolved) || isWindowsBatchScript(path) != isWindowsBatchScript(resolved)) {
		return "", errors.New("action target resolves to a different script type")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("action target must be a regular file")
	}
	return resolved, nil
}

func checkWindowsRegistrationTarget(action WindowsFileAction) error {
	if _, err := resolveWindowsTarget(action.Path, action.Kind); err != nil {
		return fmt.Errorf("check action target: %w", err)
	}
	if action.Interpreter != nil {
		if _, err := resolveWindowsPythonInterpreter(*action.Interpreter); err != nil {
			return fmt.Errorf("check Python interpreter: %w", err)
		}
	}
	return nil
}

func resolveWindowsPythonInterpreter(path string) (string, error) {
	resolved, err := resolveWindowsTarget(path, "application")
	if err != nil {
		return "", err
	}
	if !validWindowsPythonInterpreter(resolved) {
		return "", errors.New("script interpreter must resolve to python.exe or python3.exe")
	}
	return resolved, nil
}

func localWindowsDrive(path string) bool {
	root, err := syscall.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	if err != nil {
		return false
	}
	drive, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(root)))
	const (
		driveRemovable = 2
		driveFixed     = 3
		driveRAMDisk   = 6
	)
	return drive == driveRemovable || drive == driveFixed || drive == driveRAMDisk
}

func windowsSystemDirectory() (string, error) {
	var path [syscall.MAX_PATH]uint16
	length, _, callErr := getSystemDirectory.Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	if length == 0 {
		return "", callErr
	}
	if length >= uintptr(len(path)) {
		return "", errors.New("Windows system directory path exceeds the supported length")
	}
	return syscall.UTF16ToString(path[:length]), nil
}

func systemPowerShell() (string, error) {
	return systemScriptProgram("WindowsPowerShell", "v1.0", "powershell.exe")
}

func systemScriptProgram(path ...string) (string, error) {
	dir, err := windowsSystemDirectory()
	if err != nil {
		return "", err
	}
	program := filepath.Join(append([]string{dir}, path...)...)
	info, err := os.Stat(program)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("Windows script interpreter %s is unavailable", filepath.Base(program))
	}
	return program, nil
}

func readSystemTimes() (cpuTimes, bool) {
	// GetSystemTimes only covers the calling thread's primary group on larger systems.
	groups, _, _ := getActiveProcessorGroupCount.Call()
	if groups != 1 {
		return cpuTimes{}, false
	}
	var idle, kernel, user syscall.Filetime
	ok, _, _ := getSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	toUint64 := func(value syscall.Filetime) uint64 {
		return uint64(value.HighDateTime)<<32 | uint64(value.LowDateTime)
	}
	return cpuTimes{toUint64(idle), toUint64(kernel), toUint64(user)}, ok != 0
}

func readPhysicalMemory() (physicalMemory, bool) {
	// MEMORYSTATUSEX includes physical memory followed by five other size fields.
	var status struct {
		length, load               uint32
		totalBytes, availableBytes uint64
		_                          [5]uint64
	}
	status.length = uint32(unsafe.Sizeof(status))
	ok, _, _ := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&status)))
	return physicalMemory{status.load, status.totalBytes, status.availableBytes}, ok != 0
}

func readWindowsSystemVolume() (volumeSpace, bool) {
	root := windowsSystemVolumeRoot()
	if len(root) == 0 {
		return volumeSpace{}, false
	}
	var space volumeSpace
	// Both values refer to the Bridge user so they agree when a quota is active.
	err := windows.GetDiskFreeSpaceEx(&root[0], &space.freeBytes, &space.totalBytes, nil)
	return space, err == nil
}

func windowsSystemVolumeRoot() []uint16 {
	directory, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return nil
	}
	if len(directory) == 2 && directory[1] == ':' {
		directory += `\`
	}
	path, err := windows.UTF16FromString(directory)
	if err != nil {
		return nil
	}
	root := make([]uint16, len(path)+1) // The volume path may include an extra trailing backslash.
	if err := windows.GetVolumePathName(&path[0], &root[0], uint32(len(root))); err != nil ||
		windows.GetDriveType(&root[0]) != windows.DRIVE_FIXED {
		return nil
	}
	return root
}
