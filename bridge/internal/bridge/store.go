package bridge

import "pocket32.local/pocket32/bridge/internal/language"

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"pocket32.local/pocket32/protocol"
)

const maxRecordBytes = protocol.MaxMessage - 512
const maxRevision = 1<<53 - 1 // Revisions travel through JavaScript numbers.

var (
	errConflict       = errors.New("profile revision changed")
	errInvalidProfile = errors.New("invalid profile")
	errRecordTooLarge = errors.New("profile exceeds the serialized size limit")
)

type Record struct {
	Revision uint64           `json:"revision"`
	Profile  protocol.Profile `json:"profile"`
}

type Store struct {
	mu      sync.Mutex
	path    string
	library profileLibrary
}

func OpenStore(path string) (*Store, error) {
	s := &Store{path: path}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		profile := protocol.DefaultProfile()
		profile.Title = language.T(profile.Title)
		for i := range profile.Pages {
			page := &profile.Pages[i]
			page.Title = language.T(page.Title)
			for j := range page.Widgets {
				page.Widgets[j].Label = language.T(page.Widgets[j].Label)
			}
		}
		if protocol.Validate(profile) != nil {
			profile = protocol.DefaultProfile()
		}
		s.library = newLibrary(Record{1, profile})
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxLibraryBytes+1))
	if err != nil {
		return nil, err
	}
	s.library, err = decodeLibrary(data)
	if err != nil {
		return nil, fmt.Errorf("open profile library: %w", err)
	}
	return s, nil
}

// Snapshot records are immutable after publication. Callers replace an entire
// record when saving, so subscribers can serialize snapshots outside the lock.
func (s *Store) Snapshot() Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.library.active()
}

func (s *Store) Save(update Record) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(update.Revision); err != nil {
		return Record{}, err
	}
	if err := validateStoredProfile(update.Profile); err != nil {
		return Record{}, err
	}
	next := s.library.next()
	if _, exists := next.Profiles[update.Profile.ID]; !exists && len(next.Profiles) >= maxProfiles {
		return Record{}, errLibraryFull
	}
	next.ActiveID = update.Profile.ID
	next.Profiles[update.Profile.ID] = update.Profile
	return s.commit(next)
}

func writeRecord(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".profile-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return replaceRecord(file.Name(), path)
}
