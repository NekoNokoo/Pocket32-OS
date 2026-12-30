package bridge

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
)

const (
	maxWindowsLinkBytes = 1024 * 1024
	shellLinkHeaderSize = 76
)

// HeaderSize followed by the Shell Link CLSID, in the on-disk byte order.
var shellLinkPrefix = [...]byte{0x4c, 0, 0, 0, 0x01, 0x14, 0x02, 0, 0, 0, 0, 0, 0xc0, 0, 0, 0, 0, 0, 0, 0x46}

func windowsLinkDigest(reader io.Reader) ([sha256.Size]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxWindowsLinkBytes+1))
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	if len(data) > maxWindowsLinkBytes {
		return [sha256.Size]byte{}, errors.New("Windows shortcut exceeds the size limit")
	}
	if len(data) < shellLinkHeaderSize || !bytes.HasPrefix(data, shellLinkPrefix[:]) {
		return [sha256.Size]byte{}, errors.New("invalid Windows shortcut header")
	}
	return sha256.Sum256(data), nil
}
