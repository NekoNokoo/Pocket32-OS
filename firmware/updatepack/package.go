// Package updatepack signs and verifies Pocket32 X4 Pro Wi-Fi application images.
package updatepack

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

const (
	HeaderBytes   = 124
	MaxImageBytes = 0x7e0000
	magic         = "P32X4UP1"
	appMagic      = "P32X4WF1"
	descriptor    = appDescriptorStart + appDescriptorBytes
	signedBytes   = 48
	signatureMax  = 72
)

type Limits struct {
	CurrentRelease uint32
	SlotBytes      uint32
	ChipRevision   uint16
}

type Info struct {
	Release    uint32
	ImageBytes uint32
}

func Sign(image []byte, key *ecdsa.PrivateKey) ([]byte, error) {
	if key == nil || key.Curve != elliptic.P256() {
		return nil, errors.New("an ECDSA P-256 private key is required")
	}
	release, _, _, err := inspectImage(image)
	if err != nil {
		return nil, err
	}
	encoded := make([]byte, HeaderBytes+len(image))
	copy(encoded, magic)
	binary.LittleEndian.PutUint32(encoded[8:], release)
	binary.LittleEndian.PutUint32(encoded[12:], uint32(len(image)))
	digest := sha256.Sum256(image)
	copy(encoded[16:signedBytes], digest[:])
	manifest := sha256.Sum256(encoded[:signedBytes])
	signature, err := ecdsa.SignASN1(rand.Reader, key, manifest[:])
	if err != nil {
		return nil, err
	}
	encoded[signedBytes] = byte(len(signature))
	copy(encoded[signedBytes+1:], signature)
	copy(encoded[HeaderBytes:], image)
	return encoded, nil
}

// Inspect checks a container and its embedded ESP image for distribution.
func Inspect(encoded []byte) (Info, error) {
	info, _, err := packageHeader(encoded)
	if err != nil {
		return Info{}, err
	}
	_, _, err = checkedImage(encoded, info)
	return info, err
}

func Verify(encoded []byte, key *ecdsa.PublicKey, limits Limits) (Info, error) {
	if key == nil || key.Curve != elliptic.P256() {
		return Info{}, errors.New("an ECDSA P-256 public key is required")
	}
	info, end, err := packageHeader(encoded)
	if err != nil {
		return Info{}, err
	}
	if info.Release <= limits.CurrentRelease {
		return Info{}, errors.New("the update must have a newer release number")
	}
	if info.ImageBytes > limits.SlotBytes {
		return Info{}, errors.New("insufficient slot capacity")
	}
	manifest := sha256.Sum256(encoded[:signedBytes])
	if !ecdsa.VerifyASN1(key, manifest[:], encoded[signedBytes+1:end]) {
		return Info{}, errors.New("update signature is invalid")
	}
	minRev, maxRev, err := checkedImage(encoded, info)
	if err != nil {
		return Info{}, err
	}
	if limits.ChipRevision < minRev || limits.ChipRevision > maxRev {
		return Info{}, errors.New("ESP32-S3 revision is incompatible")
	}
	return info, nil
}

func packageHeader(encoded []byte) (Info, int, error) {
	if len(encoded) < HeaderBytes || string(encoded[:8]) != magic {
		return Info{}, 0, errors.New("invalid Pocket32 update header")
	}
	info := Info{binary.LittleEndian.Uint32(encoded[8:]), binary.LittleEndian.Uint32(encoded[12:])}
	if info.ImageBytes > MaxImageBytes || uint64(len(encoded)) != HeaderBytes+uint64(info.ImageBytes) {
		return Info{}, 0, errors.New("invalid package length")
	}
	end := signedBytes + 1 + int(encoded[signedBytes])
	if end <= signedBytes+1 || end > signedBytes+1+signatureMax {
		return Info{}, 0, errors.New("invalid signature length")
	}
	for _, b := range encoded[end:HeaderBytes] {
		if b != 0 {
			return Info{}, 0, errors.New("nonzero package header padding")
		}
	}
	return info, end, nil
}

func checkedImage(encoded []byte, info Info) (uint16, uint16, error) {
	image := encoded[HeaderBytes:]
	digest := sha256.Sum256(image)
	if !bytes.Equal(digest[:], encoded[16:signedBytes]) {
		return 0, 0, errors.New("update image hash does not match")
	}
	release, minRev, maxRev, err := inspectImage(image)
	if err != nil {
		return 0, 0, err
	}
	if release != info.Release {
		return 0, 0, errors.New("firmware release does not match the package")
	}
	return minRev, maxRev, nil
}

func inspectImage(image []byte) (release uint32, minRev, maxRev uint16, err error) {
	invalid := errors.New("expected an intact Pocket32 X4 Pro Wi-Fi application image")
	if len(image) < descriptor+12+sha256.Size || string(image[descriptor:descriptor+8]) != appMagic {
		return 0, 0, 0, invalid
	}
	release = binary.LittleEndian.Uint32(image[descriptor+8:])
	if release == 0 || binary.LittleEndian.Uint32(image[imageHeaderBytes+4:]) < appDescriptorBytes+12 {
		return 0, 0, 0, invalid
	}
	minRev, maxRev, err = validateApplication(image)
	if err != nil {
		return 0, 0, 0, invalid
	}
	return release, minRev, maxRev, nil
}
