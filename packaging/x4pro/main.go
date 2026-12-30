package main

import (
	"archive/zip"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pocket32.local/pocket32/firmware/updatepack"
)

const kitName = "Pocket32-X4-Pro.zip"

func main() {
	build := flag.String("build-dir", "firmware/.pio/build", "PlatformIO build directory")
	out := flag.String("out-dir", "out", "directory for the completed ZIP")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := packageKit(*build, "firmware/FIRST_RUN.md", *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(filepath.Join(*out, kitName))
}

func packageKit(build, guidePath, out string) error {
	guide, err := readRegularFile(guidePath, 256*1024)
	if err != nil {
		return fmt.Errorf("%s: %w", guidePath, err)
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(out, ".pocket32-x4pro-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()

	archive := zip.NewWriter(file)
	if err := writeEntry(archive, "FIRST_RUN.md", guide); err != nil {
		return err
	}
	var manifest strings.Builder
	seen := make(map[[32]byte]string, 3)
	for _, variant := range []string{"diagnostic", "profile", "wifi"} {
		path := filepath.Join(build, "x4pro-"+variant, "firmware.bin")
		image, err := readRegularFile(path, updatepack.MaxImageBytes)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		info, err := updatepack.InspectApplication(image)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if original := seen[info.SHA256]; original != "" {
			return fmt.Errorf("%s: duplicates the %s image", path, original)
		}
		seen[info.SHA256] = variant
		name := "Pocket32-X4-Pro-" + variant + ".bin"
		if err := writeEntry(archive, name, image); err != nil {
			return err
		}
		fmt.Fprintf(&manifest, "%x  %s\n", info.SHA256, name)
	}
	if err := writeEntry(archive, "SHA256SUMS", []byte(manifest.String())); err != nil {
		return err
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if err := file.Chmod(0644); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(out, kitName))
}

func readRegularFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > limit {
		return nil, errors.New("expected a nonempty regular file within the size limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && (len(data) == 0 || int64(len(data)) > limit) {
		err = errors.New("file became empty or exceeds the size limit")
	}
	return data, err
}

func writeEntry(archive *zip.Writer, name string, data []byte) error {
	header := &zip.FileHeader{
		Name: name, Method: zip.Deflate, Modified: time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC),
	}
	header.SetMode(0644)
	entry, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = entry.Write(data)
	return err
}
