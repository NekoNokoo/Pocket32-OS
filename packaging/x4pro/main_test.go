package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestPackageKit(t *testing.T) {
	root := t.TempDir()
	build := filepath.Join(root, "build")
	guide := filepath.Join(root, "FIRST_RUN.md")
	out := filepath.Join(root, "out")
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	write(guide, []byte("# First run\n"))
	want := map[string][]byte{"FIRST_RUN.md": read(guide)}
	var manifest bytes.Buffer
	for index, variant := range []string{"diagnostic", "profile", "wifi"} {
		image := testApplication(byte(index + 1))
		write(filepath.Join(build, "x4pro-"+variant, "firmware.bin"), image)
		name := "Pocket32-X4-Pro-" + variant + ".bin"
		fmt.Fprintf(&manifest, "%x  %s\n", sha256.Sum256(image), name)
		want[name] = image
	}
	want["SHA256SUMS"] = manifest.Bytes()
	if err := packageKit(build, guide, out); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(out, "Pocket32-X4-Pro.zip")
	original := read(file)
	archive, err := zip.NewReader(bytes.NewReader(original), int64(len(original)))
	if err != nil || len(archive.File) != len(want) {
		t.Fatalf("read kit: %v", err)
	}
	for _, entry := range archive.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		closeErr := reader.Close()
		if err != nil || closeErr != nil || !bytes.Equal(data, want[entry.Name]) {
			t.Fatalf("unexpected ZIP entry %s", entry.Name)
		}
		delete(want, entry.Name)
	}
	if len(want) != 0 {
		t.Fatal("kit is missing files")
	}
	if err := packageKit(build, guide, out); err != nil || !bytes.Equal(original, read(file)) {
		t.Fatalf("repeat packaging changed the ZIP: %v", err)
	}

	wifi := filepath.Join(build, "x4pro-wifi", "firmware.bin")
	for _, data := range [][]byte{[]byte("corrupted"), testApplication(1)} {
		write(wifi, data)
		if err := packageKit(build, guide, out); err == nil || !bytes.Equal(original, read(file)) {
			t.Fatalf("bad Wi-Fi image did not preserve the previous archive: %v", err)
		}
	}
}

func testApplication(identity byte) []byte {
	image := make([]byte, 336)
	image[0], image[1], image[23] = 0xe9, 1, 1
	binary.LittleEndian.PutUint16(image[12:], 9)
	binary.LittleEndian.PutUint32(image[28:], 256)
	binary.LittleEndian.PutUint32(image[32:], 0xabcd5432)
	image[287] = identity
	checksum := byte(0xef)
	for _, value := range image[32:288] {
		checksum ^= value
	}
	image[303] = checksum
	digest := sha256.Sum256(image[:304])
	copy(image[304:], digest[:])
	return image
}
