package clientupdate

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAuthenticatedUpdate(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	dir := t.TempDir()
	for _, name := range files {
		f, _ := w.Create(name)
		f.Write([]byte("next"))
		os.WriteFile(filepath.Join(dir, name), []byte("previous"), 0600)
	}
	w.Close()
	m := Sign(key, Build+1, b.Bytes())
	if valid(m, pub, Build+1) || !valid(m, pub, Build) {
		t.Fatal("version")
	}
	broken := m
	broken.Build++
	if valid(broken, pub, Build) {
		t.Fatal("tampered version")
	}
	if err := install(dir, m, append(b.Bytes(), 0), pub); err == nil {
		t.Fatal("bad digest")
	}
	if err := install(dir, m, b.Bytes(), pub); err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		if string(data) != "next" {
			t.Fatal(name)
		}
	}
}

func TestChannelAndRollback(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	dir := t.TempDir()
	source := t.TempDir()
	if _, err := fetch("http://invalid.local", manifestName, 40); err == nil {
		t.Fatal("HTTP accepted")
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range files {
		f, _ := w.Create(name)
		f.Write([]byte("next"))
	}
	w.Close()
	m := Sign(key, Build+1, buf.Bytes())
	raw, _ := json.Marshal(m)
	os.WriteFile(filepath.Join(source, manifestName), raw, 0600)
	os.WriteFile(filepath.Join(source, archiveName), buf.Bytes(), 0600)
	if ok, err := download(dir, source, pub, true); err != nil || !ok {
		t.Fatal(err)
	}
	if Source(dir) != source {
		t.Fatal("source missing")
	}
	if err := SetSource(dir, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, pending)); !os.IsNotExist(err) {
		t.Fatal("pending file retained")
	}
	first := filepath.Join(dir, files[0])
	os.WriteFile(first, []byte("original"), 0600)
	if err := install(dir, m, buf.Bytes(), pub); err == nil {
		t.Fatal("incomplete install accepted")
	}
	if b, _ := os.ReadFile(first); string(b) != "original" {
		t.Fatal("rollback failed")
	}
}
