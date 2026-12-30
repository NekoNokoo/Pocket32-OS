package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"pocket32.local/pocket32/protocol"
)

const deviceCardSetupName = "pocket32-setup.json"
const maxManagedDeviceIdentityBytes = 8192

func runDeviceSetup(args []string) error {
	flags := flag.NewFlagSet("device-setup", flag.ContinueOnError)
	host := flags.String("host", "", "IPv4 address of the Bridge device listener")
	port := flags.Uint("port", 47323, "TCP port of the Bridge device listener")
	card := flags.String("card", "", "root of the mounted microSD card")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	ip, err := netip.ParseAddr(*host)
	if err != nil || !isDeviceIPv4(ip) || *port == 0 || *port > 65535 || *card == "" || flags.NArg() != 0 {
		return errors.New("device-setup requires --host IPv4, --card folder and a valid TCP port")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	if _, err := prepareDeviceCard(base, *card, ip, uint16(*port)); err != nil {
		return err
	}
	fmt.Println("SD setup written to", filepath.Join(*card, deviceCardSetupName))
	fmt.Printf("Bridge flags: --device-listen %s --device-tls-managed\n", netip.AddrPortFrom(ip, uint16(*port)))
	return nil
}

func managedDeviceIdentity(base string, ip netip.Addr) string {
	return filepath.Join(base, "Pocket32", "device-tls", ip.String(), "identity.pem")
}

func prepareDeviceCard(base, card string, ip netip.Addr, port uint16) (string, error) {
	if !isDeviceIPv4(ip) || ip.As4()[0] == 0 || port == 0 {
		return "", errors.New("configuration requires a device IPv4 address and TCP port")
	}
	info, err := os.Stat(card)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("card path must be a directory")
	}
	target := filepath.Join(card, deviceCardSetupName)
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			err = os.ErrExist
		}
		return "", fmt.Errorf("card setup %q: %w", target, err)
	}

	path := managedDeviceIdentity(base, ip)
	pair, ca, err := loadManagedDeviceIdentity(path, ip)
	if errors.Is(err, os.ErrNotExist) {
		if err := createManagedDeviceIdentity(path, ip); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		pair, ca, err = loadManagedDeviceIdentity(path, ip)
	}
	if err != nil {
		return "", fmt.Errorf("managed device TLS identity %q: %w", path, err)
	}
	pin := sha256.Sum256(pair.Leaf.Raw)
	data, err := json.Marshal(protocol.DeviceSDSetup{
		Version: 1, Host: ip.String(), Port: port,
		CA:  string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw})),
		Pin: hex.EncodeToString(pin[:]),
	})
	if err != nil {
		return "", err
	}
	if _, err := protocol.ParseDeviceSDSetup(data); err != nil {
		return "", err
	}
	if err := writeDeviceSetupFile(target, append(data, '\n')); err != nil {
		return "", fmt.Errorf("card setup %q: %w", target, err)
	}
	return path, nil
}

func createManagedDeviceIdentity(path string, ip netip.Addr) error {
	destination := filepath.Dir(path)
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, ".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	bundle, err := newManagedDeviceIdentity(ip, time.Now())
	if err != nil {
		return err
	}
	if err := writeDeviceSetupFile(filepath.Join(staging, filepath.Base(path)), bundle); err != nil {
		return err
	}
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	// Promote a complete identity. A competing writer's directory is nonempty.
	if err := os.Rename(staging, destination); err != nil {
		if _, statErr := os.Stat(path); statErr == nil {
			return os.ErrExist
		}
		return err
	}
	return nil
}

func newManagedDeviceIdentity(ip netip.Addr, now time.Time) ([]byte, error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	ca := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "Pocket32 Bridge local CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(2, 0, 0),
		BasicConstraintsValid: true, IsCA: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	issuer, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, err
	}
	leaf := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "Pocket32 Bridge"},
		NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		IPAddresses:           []net.IP{net.IP(ip.AsSlice())},
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, issuer, &serverKey.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(serverKey)
	if err != nil {
		return nil, err
	}
	bundle := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...)
	return append(bundle, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})...), nil
}

func loadManagedDeviceIdentity(path string, ip netip.Addr) (tls.Certificate, *x509.Certificate, error) {
	file, err := os.Open(path)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxManagedDeviceIdentityBytes+1))
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	if len(data) > maxManagedDeviceIdentityBytes {
		return tls.Certificate{}, nil, errors.New("managed TLS identity is too large")
	}
	pair, err := tls.X509KeyPair(data, data)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	if len(pair.Certificate) != 2 {
		return tls.Certificate{}, nil, errors.New("expected a server certificate followed by its local CA")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	ca, err := x509.ParseCertificate(pair.Certificate[1])
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	if !ca.IsCA || ca.CheckSignatureFrom(ca) != nil || leaf.IsCA {
		return tls.Certificate{}, nil, errors.New("invalid managed device TLS issuer or leaf")
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: ip.String()}); err != nil {
		return tls.Certificate{}, nil, err
	}
	pair.Leaf = leaf
	return pair, ca, nil
}

func writeDeviceSetupFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	err = errors.Join(writeErr, file.Close())
	if err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
