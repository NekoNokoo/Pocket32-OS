//go:build windows

package bridge

import (
	"os"
	"slices"
	"testing"
)

func TestWindowsProcessSnapshotIncludesCurrentProcess(t *testing.T) {
	items, err := (&windowsHost{}).processes()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(items, func(item processSummary) bool {
		return item.PID == uint32(os.Getpid()) && item.Name != "" && item.Threads > 0
	}) {
		t.Fatal("running test process missing from Tool Help snapshot")
	}
}
