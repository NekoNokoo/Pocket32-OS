package updatepack

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

const (
	imageHeaderBytes   = 24
	segmentHeaderBytes = 8
	appDescriptorStart = imageHeaderBytes + segmentHeaderBytes
	appDescriptorBytes = 256
)

type ApplicationInfo struct {
	Project     string
	Version     string
	IDF         string
	ImageBytes  int
	SHA256      [sha256.Size]byte
	MinRevision uint16
	MaxRevision uint16
}

// InspectApplication checks a raw ESP32-S3 application with an appended SHA-256.
// The ESP checks do not authenticate the publisher or prove updater compatibility.
func InspectApplication(image []byte) (ApplicationInfo, error) {
	minRev, maxRev, err := validateApplication(image)
	if err != nil {
		return ApplicationInfo{}, err
	}
	app := image[appDescriptorStart : appDescriptorStart+appDescriptorBytes]
	return ApplicationInfo{
		Project:     string(appString(app[48:80])),
		Version:     string(appString(app[16:48])),
		IDF:         string(appString(app[112:144])),
		ImageBytes:  len(image),
		SHA256:      sha256.Sum256(image),
		MinRevision: minRev,
		MaxRevision: maxRev,
	}, nil
}

func appString(field []byte) []byte {
	value, _, _ := bytes.Cut(field, []byte{0})
	return value
}

func validateApplication(image []byte) (minRev, maxRev uint16, err error) {
	invalid := errors.New("expected an intact ESP32-S3 application image with an appended SHA-256")
	if len(image) < appDescriptorStart+appDescriptorBytes+sha256.Size || len(image) > MaxImageBytes ||
		image[0] != 0xe9 || image[1] == 0 || image[1] > 16 || image[23] != 1 ||
		binary.LittleEndian.Uint16(image[12:]) != 9 || binary.LittleEndian.Uint32(image[appDescriptorStart:]) != 0xabcd5432 ||
		binary.LittleEndian.Uint32(image[imageHeaderBytes+4:]) < appDescriptorBytes {
		return 0, 0, invalid
	}
	minRev = binary.LittleEndian.Uint16(image[15:])
	maxRev = binary.LittleEndian.Uint16(image[17:])
	if minRev > maxRev {
		return 0, 0, invalid
	}
	offset := imageHeaderBytes
	checksum := byte(0xef)
	for range int(image[1]) {
		if len(image)-offset < segmentHeaderBytes {
			return 0, 0, invalid
		}
		size := binary.LittleEndian.Uint32(image[offset+4:])
		offset += segmentHeaderBytes
		if uint64(size) > uint64(len(image)-offset) || size%4 != 0 {
			return 0, 0, invalid
		}
		end := offset + int(size)
		for _, b := range image[offset:end] {
			checksum ^= b
		}
		offset = end
	}
	end := (offset + 16) &^ 15
	if end+sha256.Size != len(image) || image[end-1] != checksum {
		return 0, 0, invalid
	}
	digest := sha256.Sum256(image[:end])
	if !bytes.Equal(digest[:], image[end:]) {
		return 0, 0, invalid
	}
	return minRev, maxRev, nil
}
