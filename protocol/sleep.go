package protocol

import (
	"encoding/base64"
	"errors"
	"hash/crc32"
)

type SleepSet struct {
	Bits string `json:"bits"`
}

type SleepImage struct {
	Bits string `json:"bits"`
	CRC  uint32 `json:"crc"`
}

type SleepAck struct {
	OK bool `json:"ok"`
}

type SleepSaved struct {
	Custom bool `json:"custom"`
}

func (s SleepSet) Image() (SleepImage, error) {
	if s.Bits == "" {
		return SleepImage{}, nil
	}
	pixels, err := base64.StdEncoding.Strict().DecodeString(s.Bits)
	if err != nil || len(s.Bits) != 64000 || len(pixels) != 48000 {
		return SleepImage{}, errors.New("expected a portrait 480x800 mono raster")
	}
	return SleepImage{Bits: s.Bits, CRC: crc32.ChecksumIEEE(pixels)}, nil
}
