package bridge

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const maxScriptStreamBytes = 4096

type scriptReport struct {
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	ExitCode  *int   `json:"exitCode,omitempty"`
	Truncated bool   `json:"truncated"`
}

type scriptActionResult struct {
	ID      string       `json:"id"`
	Message string       `json:"message"`
	Script  scriptReport `json:"script"`
}

type scriptPreviewHost interface {
	executeScriptPreview(ctx context.Context, id string, report *scriptReport) (ActionResult, error)
}

type scriptOutputBuffer struct {
	data      bytes.Buffer
	truncated bool
}

func (b *scriptOutputBuffer) Write(p []byte) (int, error) {
	retained := min(len(p), maxScriptStreamBytes-b.data.Len())
	b.data.Write(p[:retained])
	b.truncated = b.truncated || retained != len(p)
	return len(p), nil
}

func scriptOutputText(data []byte, legacy func([]byte) string) string {
	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		return strings.ToValidUTF8(string(data[3:]), "\uFFFD")
	}
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		order = binary.LittleEndian
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		order = binary.BigEndian
	}
	if order != nil {
		data = data[2:]
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = order.Uint16(data[2*i:])
		}
		return string(utf16.Decode(units))
	}
	if utf8.Valid(data) {
		return string(data)
	}
	if legacy != nil {
		return legacy(data)
	}
	return strings.ToValidUTF8(string(data), "\uFFFD")
}
