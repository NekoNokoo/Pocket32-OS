package bridge

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log"
	"sync"
	"time"

	"pocket32.local/pocket32/protocol"
)

type Codes struct{ Studio, Device string }

type credential struct {
	role       string
	revoked    chan struct{}
	persistent bool
}

type pairing struct {
	mu            sync.Mutex
	launchHash    [sha256.Size]byte
	launchExpires time.Time
	codes         map[string][sha256.Size]byte
	tokens        map[[sha256.Size]byte]credential
	expires       time.Time
	remaining     int
	codeRevision  uint64
	connections   map[chan struct{}]int
	store         *devicePairingStore
	actionEpoch   string
	closed        bool
}

func randomHex(size int) (string, error) {
	data := make([]byte, size)
	_, err := rand.Read(data)
	return hex.EncodeToString(data), err
}

func newPairing() (*pairing, Codes, error) {
	p := emptyPairing()
	codes, err := p.renewCodes()
	return p, codes, err
}

func emptyPairing() *pairing {
	return &pairing{tokens: make(map[[sha256.Size]byte]credential)}
}

func (p *pairing) renewCodes() (Codes, error) {
	studio, err := randomHex(6)
	if err != nil {
		return Codes{}, err
	}
	device, err := randomHex(6)
	if err != nil {
		return Codes{}, err
	}
	p.resetCodes(map[string][sha256.Size]byte{
		"studio": sha256.Sum256([]byte(studio)),
		"device": sha256.Sum256([]byte(device)),
	})
	return Codes{studio, device}, nil
}

func (p *pairing) resetCodes(codes map[string][sha256.Size]byte) (uint64, time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return 0, time.Time{}
	}
	p.codes = codes
	p.launchExpires = time.Time{}
	p.expires = time.Now().Add(10 * time.Minute)
	p.remaining = 20
	p.codeRevision++
	return p.codeRevision, p.expires
}

func (p *pairing) track(client credential) func() {
	p.mu.Lock()
	select {
	case <-client.revoked:
		p.mu.Unlock()
		return func() {}
	default:
	}
	if p.connections == nil {
		p.connections = make(map[chan struct{}]int)
	}
	p.connections[client.revoked]++
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.connections[client.revoked] == 1 {
			delete(p.connections, client.revoked)
		} else {
			p.connections[client.revoked]--
		}
	}
}

func (p *pairing) deviceStatus(address string) protocol.DeviceStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, issued := p.codes["device"]
	state := protocol.DeviceStatus{
		State: "unpaired", Address: address, CodeRevision: p.codeRevision,
		CodeAvailable: issued && p.remaining > 0 && time.Now().Before(p.expires),
	}
	for _, client := range p.tokens {
		if client.role != "device" {
			continue
		}
		state.State = "paired"
		if p.connections[client.revoked] > 0 {
			state.State = "online"
		}
		break
	}
	return state
}

func (p *pairing) revokeAll() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return errors.New("LAN pairing is closed")
	}
	if p.store != nil {
		if err := p.store.save(nil); err != nil {
			return err
		}
	}
	p.clear()
	return nil
}

func (p *pairing) close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	p.clear()
	if p.store != nil {
		return p.store.lock.Close()
	}
	return nil
}

func (p *pairing) clear() {
	p.launchExpires = time.Time{}
	for hash, client := range p.tokens {
		close(client.revoked)
		delete(p.tokens, hash)
	}
	p.codes = nil
	p.remaining = 0
}

func (p *pairing) claim(role, code, epoch string) (string, credential, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	candidate := sha256.Sum256([]byte(code))
	if len(code) == 64 {
		if role != "studio" || epoch != "" || !time.Now().Before(p.launchExpires) ||
			subtle.ConstantTimeCompare(p.launchHash[:], candidate[:]) != 1 {
			return "", credential{}, false
		}
	} else {
		if p.remaining == 0 || time.Now().After(p.expires) {
			return "", credential{}, false
		}
		p.remaining--
		expected, ok := p.codes[role]
		if !ok || subtle.ConstantTimeCompare(expected[:], candidate[:]) != 1 {
			return "", credential{}, false
		}
	}
	persistent := epoch != ""
	if persistent && (role != "device" || p.store == nil || epoch != p.actionEpoch) {
		return "", credential{}, false
	}
	token, err := randomHex(32)
	if err != nil {
		return "", credential{}, false
	}
	hash := sha256.Sum256([]byte(token))
	if p.store != nil {
		var saved *[sha256.Size]byte
		if persistent {
			saved = &hash
		}
		if err := p.store.save(saved); err != nil {
			log.Printf("save LAN pairing: %v", err)
			return "", credential{}, false
		}
	}
	if role == "studio" {
		p.launchExpires = time.Time{}
	}
	delete(p.codes, role)
	for hash, previous := range p.tokens {
		if previous.role == role {
			delete(p.tokens, hash)
			close(previous.revoked)
			break
		}
	}
	client := credential{role: role, revoked: make(chan struct{}), persistent: persistent}
	p.tokens[hash] = client
	return token, client, true
}

func (p *pairing) authenticate(token string) (credential, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	result, ok := p.tokens[sha256.Sum256([]byte(token))]
	return result, ok
}
