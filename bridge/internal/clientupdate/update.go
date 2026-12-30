// Package clientupdate handles Windows desktop releases only. No SD or
// firmware operations are exposed through this package.
package clientupdate

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Increment for each public build, including the signer invocation.
const Build = 6
const maxZip = 180 << 20
const manifestName = "Pocket32-Windows.json"
const archiveName = "Pocket32-Windows-x64.zip"

var files = []string{"Pocket32-Studio.exe", "Pocket32-Bridge-win64.exe", "Pocket32-Update-win64.exe", "Pocket32.exe"}

type Manifest struct {
	Build     uint64 `json:"build"`
	Digest    string `json:"sha256"`
	Signature []byte `json:"signature"`
}

func (m Manifest) message() []byte {
	return []byte(fmt.Sprintf("Pocket32-Windows-x64/v1\n%d\n%s\n", m.Build, m.Digest))
}
func Sign(key ed25519.PrivateKey, build uint64, data []byte) Manifest {
	m := Manifest{Build: build, Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
	m.Signature = ed25519.Sign(key, m.message())
	return m
}
func valid(m Manifest, key ed25519.PublicKey, floor uint64) bool {
	digest, err := hex.DecodeString(m.Digest)
	return err == nil && len(digest) == sha256.Size && m.Build > floor && len(key) == ed25519.PublicKeySize && ed25519.Verify(key, m.message(), m.Signature)
}
func check(m Manifest, b []byte, key ed25519.PublicKey) bool {
	return valid(m, key, Build) && fmt.Sprintf("%x", sha256.Sum256(b)) == m.Digest
}
func readLimit(r io.Reader, n int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, n+1))
	if err != nil || int64(len(b)) > n {
		return nil, errors.New("invalid data size")
	}
	return b, nil
}
func fetch(source, name string, limit int64) ([]byte, error) {
	if filepath.IsAbs(source) && !strings.HasPrefix(source, `\\`) {
		f, err := os.Open(filepath.Join(source, name))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
			return nil, errors.New("regular file required")
		}
		return readLimit(f, limit)
	}
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("expected HTTPS release directory")
	}
	client := http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 6 {
			return errors.New("invalid redirect")
		}
		return nil
	}}
	res, err := client.Get(u.JoinPath(name).String())
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("release unavailable")
	}
	return readLimit(res.Body, limit)
}

func install(dir string, m Manifest, b []byte, key ed25519.PublicKey) error {
	if !check(m, b, key) {
		return errors.New("unverified client update")
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".p32-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, name := range files {
		f, err := z.Open(name)
		if err != nil {
			return err
		}
		data, err := readLimit(f, 256<<20)
		f.Close()
		if err != nil || len(data) == 0 {
			return errors.New("invalid executable")
		}
		if err := os.WriteFile(filepath.Join(stage, name), data, 0700); err != nil {
			return err
		}
	}
	backup, err := os.MkdirTemp(dir, ".p32-previous-")
	if err != nil {
		return err
	}
	var moved []string
	restore := func(cause error) error {
		for i := len(moved) - 1; i >= 0; i-- {
			name := moved[i]
			dest := filepath.Join(dir, name)
			if _, err := os.Lstat(dest); err == nil {
				if err := os.Rename(dest, filepath.Join(stage, name)); err != nil {
					return errors.Join(cause, err)
				}
			}
			if err := os.Rename(filepath.Join(backup, name), dest); err != nil {
				return errors.Join(cause, err)
			}
		}
		return cause
	}
	for _, name := range files {
		dest := filepath.Join(dir, name)
		if st, err := os.Lstat(dest); err != nil || !st.Mode().IsRegular() {
			return restore(errors.New("portable client required"))
		}
		if err := os.Rename(dest, filepath.Join(backup, name)); err != nil {
			return restore(err)
		}
		moved = append(moved, name)
		if err := os.Rename(filepath.Join(stage, name), dest); err != nil {
			return restore(err)
		}
	}
	return nil
}

// Settings and verified downloads are per portable installation.
func atomicWrite(dir, name string, b []byte) error {
	tmp, err := os.CreateTemp(dir, ".p32-download-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	closeErr := tmp.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

const pending = ".pocket32-next"
const config = ".pocket32-updates"

func Source(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, config))
	if err != nil || len(data) > 2048 {
		return ""
	}
	return strings.TrimSpace(string(data))
}
func SetSource(dir, source string) error {
	if len(source) > 2048 {
		return errors.New("source too long")
	}
	if source != Source(dir) {
		if err := os.Remove(filepath.Join(dir, pending)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return atomicWrite(dir, config, []byte(source))
}
func publicKey() ed25519.PublicKey              { b, _ := hex.DecodeString(publicHex); return b }
func Download(dir, source string) (bool, error) { return download(dir, source, publicKey(), false) }
func Enable(dir, source string) (bool, error)   { return download(dir, source, publicKey(), true) }
func download(dir, source string, key ed25519.PublicKey, enable bool) (bool, error) {
	raw, err := fetch(source, manifestName, 4096)
	if err != nil {
		return false, err
	}
	var m Manifest
	if json.Unmarshal(raw, &m) != nil || !valid(m, key, 0) {
		return false, errors.New("unsigned release")
	}
	if m.Build <= Build {
		if enable {
			return false, SetSource(dir, source)
		}
		return false, nil
	}
	data, err := fetch(source, archiveName, maxZip)
	if err != nil {
		return false, err
	}
	if !check(m, data, key) {
		return false, errors.New("digest mismatch")
	}
	if enable {
		if err := SetSource(dir, source); err != nil {
			return false, err
		}
	}
	if Source(dir) != source {
		return false, errors.New("channel changed")
	}
	header, _ := json.Marshal(m)
	return true, atomicWrite(dir, pending, append(append(header, '\n'), data...))
}
func Apply(dir string) (bool, error) {
	f, err := os.Open(filepath.Join(dir, pending))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	b, err := readLimit(f, maxZip+4097)
	f.Close()
	if err != nil {
		return false, err
	}
	head, data, ok := bytes.Cut(b, []byte{'\n'})
	var m Manifest
	if !ok || len(head) > 4096 || json.Unmarshal(head, &m) != nil {
		return false, errors.New("invalid staged release")
	}
	if err := install(dir, m, data, publicKey()); err != nil {
		return false, err
	}
	_ = os.Remove(filepath.Join(dir, pending))
	return true, nil
}

// VerifyRelease checks the exact pair intended for distribution.
func VerifyRelease(raw, archive []byte) bool {
	var m Manifest
	return json.Unmarshal(raw, &m) == nil && m.Build == Build && valid(m, publicKey(), 0) && fmt.Sprintf("%x", sha256.Sum256(archive)) == m.Digest
}
