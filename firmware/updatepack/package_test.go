package updatepack

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"testing"
)

func testImage(release uint32) []byte {
	image := make([]byte, 352)
	image[0], image[1], image[23] = 0xe9, 1, 1
	binary.LittleEndian.PutUint16(image[12:], 9)
	binary.LittleEndian.PutUint16(image[15:], 1)
	binary.LittleEndian.PutUint16(image[17:], 199)
	binary.LittleEndian.PutUint32(image[28:], 272)
	binary.LittleEndian.PutUint32(image[32:], 0xabcd5432)
	copy(image[288:], "P32X4WF1")
	binary.LittleEndian.PutUint32(image[296:], release)
	return finishTestImage(image)
}

func finishTestImage(image []byte) []byte {
	sum := byte(0xef)
	for _, b := range image[32:304] {
		sum ^= b
	}
	image[319] = sum
	digest := sha256.Sum256(image[:320])
	copy(image[320:], digest[:])
	return image
}

func TestInspectRawApplication(t *testing.T) {
	image := testImage(27)
	copy(image[48:], "test-build")
	copy(image[80:], "test-project")
	copy(image[144:], "test-idf")
	finishTestImage(image)
	info, err := InspectApplication(image)
	if err != nil || info.Project != "test-project" || info.Version != "test-build" || info.IDF != "test-idf" ||
		info.ImageBytes != len(image) || info.SHA256 != sha256.Sum256(image) || info.MinRevision != 1 || info.MaxRevision != 199 {
		t.Fatalf("unexpected application metadata: %+v %v", info, err)
	}

	foreign := slices.Clone(image)
	clear(foreign[288:300])
	finishTestImage(foreign)
	if _, err := InspectApplication(foreign); err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Sign(foreign, key); err == nil {
		t.Fatal("signed an application without the Pocket32 descriptor")
	}

	modified := slices.Clone(image)
	modified[80] ^= 1
	invalidSize := slices.Clone(image)
	binary.LittleEndian.PutUint32(invalidSize[28:], 0xffffffff)
	for _, invalid := range [][]byte{modified, invalidSize, image[:32], append(slices.Clone(image), 0)} {
		if _, err := InspectApplication(invalid); err == nil {
			t.Fatal("accepted a damaged or incomplete application")
		}
	}
}

func TestSignedPackageAndCompatibility(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	image := testImage(27)
	pack, err := Sign(image, key)
	if err != nil {
		t.Fatal(err)
	}
	inspected, err := Inspect(pack)
	if err != nil || inspected.Release != 27 || inspected.ImageBytes != uint32(len(image)) {
		t.Fatalf("distribution inspection: %+v %v", inspected, err)
	}
	modifiedBody := slices.Clone(pack)
	modifiedBody[len(modifiedBody)-1] ^= 1
	if _, err := Inspect(modifiedBody); err == nil {
		t.Fatal("accepted a changed package for distribution")
	}
	limits := Limits{CurrentRelease: 26, SlotBytes: 1024, ChipRevision: 101}
	got, err := Verify(pack, &key.PublicKey, limits)
	if err != nil || got.Release != 27 || got.ImageBytes != uint32(len(image)) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, invalid := range []Limits{
		{CurrentRelease: 27, SlotBytes: 1024, ChipRevision: 101},
		{CurrentRelease: 26, SlotBytes: 100, ChipRevision: 101},
		{CurrentRelease: 26, SlotBytes: 1024, ChipRevision: 200},
	} {
		if _, err := Verify(pack, &key.PublicKey, invalid); err == nil {
			t.Fatalf("accepted limits %+v", invalid)
		}
	}
	for _, off := range []int{0, 8, 16, 49, len(pack) - 1} {
		tampered := slices.Clone(pack)
		tampered[off] ^= 1
		if _, err := Verify(tampered, &key.PublicKey, limits); err == nil {
			t.Fatalf("accepted edit at %d", off)
		}
	}
	if _, err := Verify(append(slices.Clone(pack), 0), &key.PublicKey, limits); err == nil {
		t.Fatal("accepted trailing data")
	}
	if _, err := Sign(image[:len(image)-1], key); err == nil {
		t.Fatal("signed truncated ESP image")
	}
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(pack, &other.PublicKey, limits); err == nil {
		t.Fatal("accepted an untrusted signature")
	}
}
