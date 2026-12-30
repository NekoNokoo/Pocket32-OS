//go:build windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

const uninstallRegistryPath = `Software\Microsoft\Windows\CurrentVersion\Uninstall`

type windowsApplicationCache struct {
	mu       sync.Mutex
	readAt   time.Time
	snapshot applicationSnapshot
	err      error
}

func (h *windowsHost) installedApplications(refresh bool) (applicationSnapshot, error) {
	cache := &h.applications
	cache.mu.Lock()
	defer cache.mu.Unlock()
	age := time.Since(cache.readAt)
	if age >= 30*time.Second || (refresh && age >= time.Second) {
		cache.snapshot, cache.err = readWindowsApplications()
		cache.readAt = time.Now()
	}
	return cache.snapshot, cache.err
}

func readWindowsApplications() (applicationSnapshot, error) {
	var result applicationSnapshot
	var sourcesRead int
	appendSource := func(snapshot applicationSnapshot, err error) {
		if err == nil {
			sourcesRead++
		}
		result.Items = append(result.Items, snapshot.Items...)
		result.Partial = result.Partial || snapshot.Partial || err != nil
	}
	appendSource(readDesktopApplications(registry.LOCAL_MACHINE, uninstallRegistryPath, registry.WOW64_64KEY))
	appendSource(readDesktopApplications(registry.LOCAL_MACHINE, uninstallRegistryPath, registry.WOW64_32KEY))
	appendSource(readDesktopApplications(registry.CURRENT_USER, uninstallRegistryPath, 0))
	appendSource(readPackagedApplications())
	if sourcesRead == 0 && len(result.Items) == 0 {
		return applicationSnapshot{}, errors.New("unable to read Windows application sources")
	}
	return result, nil
}

func readDesktopApplications(root registry.Key, path string, view uint32) (applicationSnapshot, error) {
	key, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS|view)
	if errors.Is(err, registry.ErrNotExist) {
		return applicationSnapshot{}, nil
	}
	if err != nil {
		return applicationSnapshot{}, err
	}
	defer key.Close()
	names, err := key.ReadSubKeyNames(applicationScanLimit + 1)
	if !errors.Is(err, io.EOF) && err != nil {
		return applicationSnapshot{}, err
	}
	result := applicationSnapshot{Partial: len(names) > applicationScanLimit}
	for _, name := range names[:min(len(names), applicationScanLimit)] {
		entry, err := registry.OpenKey(key, name, registry.QUERY_VALUE|view)
		if err != nil {
			result.Partial = result.Partial || !errors.Is(err, registry.ErrNotExist)
			continue
		}
		item := readDesktopApplication(entry)
		entry.Close()
		if item.Name != "" {
			result.Items = append(result.Items, item)
		}
	}
	return result, nil
}

func readDesktopApplication(key registry.Key) installedApplication {
	if hidden, _, _ := key.GetIntegerValue("SystemComponent"); hidden == 1 {
		return installedApplication{}
	}
	name, _, _ := key.GetStringValue("DisplayName")
	version, _, _ := key.GetStringValue("DisplayVersion")
	publisher, _, _ := key.GetStringValue("Publisher")
	return installedApplication{Name: name, Version: version, Publisher: publisher, Source: "desktop"}
}

// Appx is loaded from Windows PowerShell's system modules. No request values are passed to it.
const listPackageCommand = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$WarningPreference = 'SilentlyContinue'
Import-Module -Name (Join-Path $PSHOME 'Modules\Appx\Appx.psd1')
$items = @(Appx\Get-AppxPackage -PackageTypeFilter Main | Select-Object -First 8193 | ForEach-Object {
    @{ name = $_.Name; version = $_.Version.ToString() }
})
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
[Console]::Write((ConvertTo-Json -InputObject $items -Compress))
`

const maxPackageListBytes = 1024 * 1024

type packageListOutput struct{ buffer bytes.Buffer }

func (b *packageListOutput) Write(p []byte) (int, error) {
	if len(p) > maxPackageListBytes-b.buffer.Len() {
		return 0, errors.New("Windows package list exceeds the output limit")
	}
	return b.buffer.Write(p)
}

func readPackagedApplications() (applicationSnapshot, error) {
	shell, err := systemPowerShell()
	if err != nil {
		return applicationSnapshot{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", listPackageCommand)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.WaitDelay = 500 * time.Millisecond
	var output packageListOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return applicationSnapshot{}, err
	}
	var items []installedApplication
	if err := json.Unmarshal(output.buffer.Bytes(), &items); err != nil {
		return applicationSnapshot{}, err
	}
	result := applicationSnapshot{Items: items[:min(len(items), applicationScanLimit)], Partial: len(items) > applicationScanLimit}
	for i := range result.Items {
		result.Items[i].Source = "packaged"
	}
	return result, nil
}
