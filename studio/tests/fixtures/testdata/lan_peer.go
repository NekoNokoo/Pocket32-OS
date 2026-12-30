package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"hash/crc32"
	"log"
	"math/big"
	"net"
	"os"
	"time"

	"github.com/gorilla/websocket"
	"pocket32.local/pocket32/protocol"
)

func main() {
	if len(os.Args) != 4 {
		log.Fatal("expected cert or pair and two arguments")
	}
	var err error
	switch os.Args[1] {
	case "cert":
		err = writeCertificate(os.Args[2], os.Args[3])
	case "pair", "picture":
		err = pair(os.Args[2], os.Args[3])
	default:
		err = fmt.Errorf("unexpected command")
	}
	if err != nil {
		log.Fatal(err)
	}
}

func writeCertificate(certFile, keyFile string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	cert := x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, &cert, &cert, &key.PublicKey, key)
	if err != nil {
		return err
	}
	private, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: private}), 0600); err != nil {
		return err
	}
	return os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600)
}

func pair(certFile, address string) error {
	cert, err := os.ReadFile(certFile)
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(cert) {
		return fmt.Errorf("invalid fixture certificate")
	}
	reader := bufio.NewScanner(os.Stdin)
	if !reader.Scan() {
		return fmt.Errorf("missing pairing code")
	}
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	socket, _, err := dialer.Dial(address, nil)
	if err != nil {
		return err
	}
	defer socket.Close()
	var response protocol.Message
	if err := socket.ReadJSON(&response); err != nil {
		return err
	}
	if response.Type != "hello" {
		return fmt.Errorf("expected hello")
	}
	if err := socket.WriteJSON(protocol.NewMessage("pair.request", "pair", map[string]string{"role": "device", "code": reader.Text()})); err != nil {
		return err
	}
	if err := socket.ReadJSON(&response); err != nil {
		return err
	}
	if response.Type != "pair.response" {
		return fmt.Errorf("pairing failed")
	}
	if os.Args[1] == "picture" {
		if err := socket.WriteJSON(protocol.NewMessage("sleep.ready", "ready", struct{}{})); err != nil {
			return err
		}
		if err := socket.WriteJSON(protocol.NewMessage("eink.ready", "ink", protocol.EinkSettings{FullAfter: 12})); err != nil {
			return err
		}
		if err := socket.WriteJSON(protocol.NewMessage("power.ready", "power", protocol.PowerSettings{Minutes: 5, KeepOnline: true, KeepCharging: true, AfterDisconnect: true})); err != nil {
			return err
		}
		for _, size := range []int{48000, 0} {
			for {
				var msg protocol.Message
				if err := socket.ReadJSON(&msg); err != nil {
					return err
				}
				if msg.Type == "power.set" {
					cfg, err := protocol.Decode[protocol.PowerSettings](msg.Payload)
					if err != nil || cfg.Minutes != 17 || !cfg.KeepOnline || cfg.KeepCharging || !cfg.AfterDisconnect {
						return fmt.Errorf("wrong power settings")
					}
					if err := socket.WriteJSON(protocol.NewMessage("power.ready", "updated", cfg)); err != nil {
						return err
					}
					if err := socket.WriteJSON(protocol.NewMessage("power.ack", msg.RequestID, protocol.SleepAck{OK: true})); err != nil {
						return err
					}
					continue
				}
				if msg.Type == "eink.set" || msg.Type == "eink.clear" {
					if msg.Type == "eink.set" {
						cfg, err := protocol.Decode[protocol.EinkSettings](msg.Payload)
						if err != nil || cfg.Mode != 2 || cfg.FullAfter != 300 {
							return fmt.Errorf("wrong settings")
						}
					}
					if err := socket.WriteJSON(protocol.NewMessage("eink.ack", msg.RequestID, protocol.SleepAck{OK: true})); err != nil {
						return err
					}
					continue
				}
				if msg.Type != "sleep.image" {
					continue
				}
				image, err := protocol.Decode[protocol.SleepImage](msg.Payload)
				if err != nil {
					return err
				}
				raw, err := base64.StdEncoding.DecodeString(image.Bits)
				if err != nil || len(raw) != size || crc32.ChecksumIEEE(raw) != image.CRC {
					return fmt.Errorf("invalid sleep frame")
				}
				if size > 0 && (raw[0] != 255 || raw[59] != 0) {
					return fmt.Errorf("incorrect polarity or crop")
				}
				if err := socket.WriteJSON(protocol.NewMessage("sleep.ack", msg.RequestID, protocol.SleepAck{OK: true})); err != nil {
					return err
				}
				break
			}
		}
	}
	for {
		if _, _, err := socket.ReadMessage(); err != nil {
			return nil
		}
	}
}
