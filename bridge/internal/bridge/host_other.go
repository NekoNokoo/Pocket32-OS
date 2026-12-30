//go:build !windows

package bridge

import "errors"

func checkWindowsRegistrationTarget(WindowsFileAction) error { return nil }

func NewNativeHost(string, uint16) (HostAdapter, error) {
	return nil, errors.New("native Bridge requires Windows; use --mock for synthetic telemetry")
}
