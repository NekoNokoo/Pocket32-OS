package main

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"pocket32.local/pocket32/firmware/updatepack"
)

const usage = "usage: pocket-update pack|verify|inspect-image [flags]"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) < 1 {
		return errors.New(usage)
	}
	switch args[0] {
	case "inspect-image":
		return inspectImage(args[1:])
	case "pack":
		flags := flag.NewFlagSet("pack", flag.ContinueOnError)
		keyPath := flags.String("key", "", "ECDSA P-256 private key PEM")
		imagePath := flags.String("image", "", "Pocket32 application .bin")
		out := flags.String("out", "", "new .p32u package")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *keyPath == "" || *imagePath == "" || *out == "" || flags.NArg() != 0 {
			return errors.New("pack requires -key, -image and -out")
		}
		block, err := loadPEM(*keyPath)
		if err != nil {
			return err
		}
		var key *ecdsa.PrivateKey
		switch block.Type {
		case "EC PRIVATE KEY":
			key, err = x509.ParseECPrivateKey(block.Bytes)
		case "PRIVATE KEY":
			var parsed any
			parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
			key, _ = parsed.(*ecdsa.PrivateKey)
		default:
			return errors.New("unsupported private key PEM type")
		}
		if err != nil || key == nil {
			return errors.New("invalid EC private key")
		}
		image, err := readBounded(*imagePath, updatepack.MaxImageBytes)
		if err != nil {
			return err
		}
		data, err := updatepack.Sign(image, key)
		if err != nil {
			return err
		}
		return writeNew(*out, data)
	case "verify":
		flags := flag.NewFlagSet("verify", flag.ContinueOnError)
		keyPath := flags.String("key", "", "ECDSA P-256 public key PEM")
		path := flags.String("package", "", "Pocket32 .p32u package")
		current := flags.Uint64("current", 0, "installed release")
		slot := flags.Uint64("slot", updatepack.MaxImageBytes, "inactive slot bytes")
		chip := flags.Uint64("chip-rev", 0, "ESP32-S3 chip revision (major*100+minor)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *keyPath == "" || *path == "" || *slot > updatepack.MaxImageBytes || *slot == 0 ||
			*current > 1<<32-1 || *chip > 1<<16-1 || flags.NArg() != 0 {
			return errors.New("verify requires -key, -package and supported limits")
		}
		block, err := loadPEM(*keyPath)
		if err != nil {
			return err
		}
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		key, ok := parsed.(*ecdsa.PublicKey)
		if block.Type != "PUBLIC KEY" || err != nil || !ok {
			return errors.New("invalid EC public key")
		}
		data, err := readBounded(*path, updatepack.MaxImageBytes+updatepack.HeaderBytes)
		if err != nil {
			return err
		}
		item, err := updatepack.Verify(data, key, updatepack.Limits{
			CurrentRelease: uint32(*current), SlotBytes: uint32(*slot), ChipRevision: uint16(*chip),
		})
		if err != nil {
			return err
		}
		fmt.Printf("Verified Pocket32 X4 Pro Wi-Fi release %d, %d application bytes\n", item.Release, item.ImageBytes)
		return nil
	default:
		return errors.New(usage)
	}
}

func inspectImage(args []string) error {
	flags := flag.NewFlagSet("inspect-image", flag.ContinueOnError)
	path := flags.String("image", "", "raw ESP32-S3 application .bin")
	slot := flags.Int64("slot", -1, "inactive slot size in bytes, if known")
	chip := flags.Int64("chip-rev", -1, "ESP32-S3 revision (major*100+minor), if known")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *path == "" || *slot < -1 || *slot == 0 || *slot > 1<<32-1 ||
		*chip < -1 || *chip > 1<<16-1 || flags.NArg() != 0 {
		return errors.New("inspect-image requires -image and supported limits")
	}
	data, err := readBounded(*path, updatepack.MaxImageBytes)
	if err != nil {
		return err
	}
	info, err := updatepack.InspectApplication(data)
	if err != nil {
		return err
	}
	fmt.Printf("ESP32-S3 application, %d bytes\nSHA-256 %x\n", info.ImageBytes, info.SHA256)
	fmt.Printf("Project %q, version %q, ESP-IDF %q\n", info.Project, info.Version, info.IDF)
	fmt.Printf("Header chip revision range %d.%02d to %d.%02d\n",
		info.MinRevision/100, info.MinRevision%100, info.MaxRevision/100, info.MaxRevision%100)
	fmt.Println("File integrity checked. Factory updater acceptance and recovery require device validation.")
	if *slot > 0 && int64(info.ImageBytes) > *slot {
		return fmt.Errorf("application size exceeds the supplied slot of %d bytes", *slot)
	}
	if *chip >= 0 && (*chip < int64(info.MinRevision) || *chip > int64(info.MaxRevision)) {
		return errors.New("supplied ESP32-S3 revision is outside the image header range")
	}
	if *slot > 0 {
		fmt.Printf("Fits the supplied slot of %d bytes\n", *slot)
	}
	if *chip >= 0 {
		fmt.Printf("Supplied revision %d.%02d is within the image header range\n", *chip/100, *chip%100)
	}
	return nil
}

func loadPEM(path string) (*pem.Block, error) {
	data, err := readBounded(path, 4096)
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(data)
	if block == nil || len(rest) != 0 {
		return nil, errors.New("expected one PEM key block")
	}
	return block, nil
}

func readBounded(path string, max int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > max {
		return nil, errors.New("expected a regular file within the size limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, max+1))
	if err == nil && int64(len(data)) > max {
		err = errors.New("file exceeds the size limit")
	}
	return data, err
}

func writeNew(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}
