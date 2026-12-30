package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"pocket32.local/pocket32/bridge/internal/language"

	"pocket32.local/pocket32/firmware/updatepack"
	"pocket32.local/pocket32/protocol"
)

// DeviceUpdatePackage owns the immutable bytes of one locally selected release.
type DeviceUpdatePackage struct {
	id      string
	release uint32
	data    []byte
}

func OpenDeviceUpdatePackage(path string) (*DeviceUpdatePackage, error) {
	const max = updatepack.HeaderBytes + updatepack.MaxImageBytes
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > max {
		return nil, errors.New("expected a regular Pocket32 update package within the size limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, max+1))
	if err != nil {
		return nil, err
	}
	release, err := updatepack.Inspect(data)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	return &DeviceUpdatePackage{id: hex.EncodeToString(digest[:]), release: release.Release, data: data}, nil
}

func (d *DeviceEndpoint) updateMessage(m protocol.Message) protocol.Message {
	unavailable := func() protocol.Message {
		return failure(m.RequestID, "update_unavailable", language.T("Нет более новой сборки"))
	}
	if m.Type == "update.offer" {
		req, err := protocol.Decode[protocol.UpdateOfferRequest](m.Payload)
		if err != nil {
			return failure(m.RequestID, "invalid_payload", language.T("Укажите текущий номер сборки"))
		}
		if d.update == nil || req.Current >= d.update.release {
			return unavailable()
		}
		return protocol.NewMessage("update.offer", m.RequestID, protocol.UpdateOffer{
			ID: d.update.id, Header: d.update.data[:updatepack.HeaderBytes],
		})
	}
	req, err := protocol.Decode[protocol.UpdateChunkRequest](m.Payload)
	if err != nil {
		return failure(m.RequestID, "invalid_payload", language.T("Неверный ID или смещение блока"))
	}
	if d.update == nil {
		return unavailable()
	}
	if req.ID != d.update.id || req.Offset%protocol.UpdateChunkBytes != 0 || uint64(req.Offset) >= uint64(len(d.update.data)) {
		return failure(m.RequestID, "invalid_payload", language.T("Неверный ID или смещение блока"))
	}
	offset := int(req.Offset)
	end := min(offset+protocol.UpdateChunkBytes, len(d.update.data))
	return protocol.NewMessage("update.chunk", m.RequestID, protocol.UpdateChunk{
		ID: d.update.id, Offset: req.Offset, Data: d.update.data[offset:end],
	})
}
