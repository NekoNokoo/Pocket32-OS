package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"pocket32.local/pocket32/protocol"
)

const maxDevicePairingBytes = 512

type devicePairingRecord struct {
	Version int    `json:"v"`
	Scope   string `json:"scope"`
	Hash    string `json:"hash"`
}

type devicePairingStore struct {
	path  string
	scope string
	lock  *os.File
}

func restoreDevicePairing(path, scope string) (*pairing, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = lock.Close()
		}
	}()
	acquired, err := tryExclusiveFileLock(lock)
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, errors.New("LAN pairing store is already in use")
	}
	store := &devicePairingStore{path: path, scope: scope, lock: lock}
	hash, err := store.load()
	if err != nil {
		return nil, err
	}
	epoch, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	pairing := emptyPairing()
	pairing.store = store
	pairing.actionEpoch = epoch
	if hash != nil {
		pairing.tokens[*hash] = credential{role: "device", revoked: make(chan struct{}), persistent: true}
	}
	keep = true
	return pairing, nil
}

func (s *devicePairingStore) load() (*[sha256.Size]byte, error) {
	file, err := os.Open(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxDevicePairingBytes+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, err
	}
	record, err := protocol.DecodeDocument[devicePairingRecord](data, maxDevicePairingBytes)
	if err != nil || record.Version != 1 || record.Scope == "" {
		return nil, errors.New("invalid saved LAN pairing record")
	}
	var hash [sha256.Size]byte
	if record.Hash != "" {
		if count, err := hex.Decode(hash[:], []byte(record.Hash)); err != nil || count != len(hash) {
			return nil, errors.New("invalid saved LAN pairing digest")
		}
	}
	if record.Scope != s.scope {
		return nil, s.save(nil)
	}
	if record.Hash == "" {
		return nil, nil
	}
	return &hash, nil
}

func (s *devicePairingStore) save(hash *[sha256.Size]byte) error {
	record := devicePairingRecord{Version: 1, Scope: s.scope}
	if hash != nil {
		record.Hash = hex.EncodeToString(hash[:])
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return writeRecord(s.path, data)
}
