package main

import (
	"archive/zip"
	"debug/pe"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const portableName = "Pocket32-Windows-x64.zip"

type portableEntry struct {
	source string
	name   string
}

var binaries = []portableEntry{
	{"Pocket32.exe", "Pocket32.exe"},
	{"Pocket32-Bridge-win64.exe", "Pocket32-Bridge-win64.exe"},
	{"studio/Pocket32-Studio.exe", "Pocket32-Studio.exe"},
	{"Pocket32-Update-win64.exe", "Pocket32-Update-win64.exe"},
}

var notices = []string{
	"dotnet-license.txt",
	"dotnet-third-party.txt",
	"webview2-sdk-license.txt",
	"webview2-sdk-notices.txt",
	"windows-desktop-license.txt",
}

var projectFiles = []string{
	"HARDWARE.md",
	"PROTOCOL.md",
	"LICENSE",
	"studio/public/assets/pocket32.svg",
	"README.md",
	"README.ru.md",
	"README.en.md",
	"languages/README.md",
	"docs/en/START.md",
	"docs/en/DEVELOPMENT.md",
	"docs/en/GALLERY.md",
	"CONTRIBUTING.md",
	"docs/en/images/landscape-1.png",
	"docs/en/images/landscape-2.png",
	"docs/en/images/landscape-3.png",
	"docs/en/images/landscape-4.png",
	"docs/en/images/landscape-5.png",
	"docs/en/images/landscape-6.png",
	"docs/en/images/landscape-7.png",
	"docs/en/images/landscape-8.png",
	"docs/en/images/portrait-1.png",
	"docs/en/images/portrait-2.png",
	"docs/en/images/portrait-3.png",
	"docs/en/images/portrait-4.png",
	"docs/en/images/portrait-5.png",
	"docs/en/images/portrait-6.png",
	"docs/en/images/portrait-7.png",
	"docs/en/images/portrait-8.png",
	"SECURITY.md",
	"THIRD_PARTY_NOTICES.md",
	"design-system/fonts/OFL-JetBrainsMono.txt",
	"design-system/fonts/OFL-Manrope.txt",
	"firmware/README.md",
	"firmware/FIRST_RUN.md",
	"firmware/UPDATE.md",
	"firmware/provision-wifi.py",
	"protocol/device-sd-setup.schema.json",
	"protocol/launcher.md",
	"protocol/app-actions.md",
	"protocol/sleep.md",
	"protocol/app-actions.schema.json",
	"protocol/sleep.schema.json",
	"relay/README.md",
}

func main() {
	output := flag.String("out-dir", "out", "folder with Bridge, Update and studio publish output")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := packagePortable(".", *output); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(filepath.Join(*output, portableName))
}

func packagePortable(root, output string) error {
	file, err := os.CreateTemp(output, ".pocket32-portable-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()

	archive := zip.NewWriter(file)
	for _, entry := range binaries {
		if err := addPortableFile(archive, output, entry.source, entry.name); err != nil {
			return err
		}
	}
	for _, name := range notices {
		if err := addPortableFile(archive, output, "studio/licenses/"+name, "licenses/"+name); err != nil {
			return err
		}
	}
	for _, name := range projectFiles {
		if err := addPortableFile(archive, root, name, name); err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(output, portableName))
}

func addPortableFile(archive *zip.Writer, base, source, name string) error {
	path := filepath.Join(base, filepath.FromSlash(source))
	input, err := os.Open(path)
	if err != nil {
		return err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("%s: expected a nonempty regular file", path)
	}
	if strings.HasSuffix(name, ".exe") {
		if err := checkWindowsX64(input); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	entry, err := archive.CreateHeader(&zip.FileHeader{
		Name: name, Method: zip.Deflate, Modified: time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		return err
	}
	if _, err := io.Copy(entry, input); err != nil {
		return fmt.Errorf("archive %s: %w", path, err)
	}
	return nil
}

func checkWindowsX64(input io.ReaderAt) error {
	image, err := pe.NewFile(input)
	if err != nil {
		return fmt.Errorf("read executable: %w", err)
	}
	defer image.Close()
	_, is64Bit := image.OptionalHeader.(*pe.OptionalHeader64)
	if image.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || !is64Bit ||
		image.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 || image.Characteristics&pe.IMAGE_FILE_DLL != 0 {
		return errors.New("expected a Windows x64 executable")
	}
	return nil
}
