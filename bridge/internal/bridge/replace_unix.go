//go:build !windows

package bridge

import "os"

func replaceRecord(source, destination string) error {
	return os.Rename(source, destination)
}
