package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"pocket32.local/pocket32/protocol"
)

const (
	profileStorageVersion = 2
	maxProfiles           = 16
	maxLibraryBytes       = maxProfiles*maxRecordBytes + 4096
)

var (
	errProfileMissing = errors.New("profile not found")
	errActiveProfile  = errors.New("the active profile cannot be deleted")
	errLibraryFull    = errors.New("profile library is full")
)

type profileLibrary struct {
	StorageVersion int                         `json:"storageVersion"`
	Revision       uint64                      `json:"revision"`
	ActiveID       string                      `json:"activeId"`
	Profiles       map[string]protocol.Profile `json:"profiles"`
}

type ProfileSummary struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type ProfileCatalog struct {
	Revision uint64           `json:"revision"`
	ActiveID string           `json:"activeId"`
	Profiles []ProfileSummary `json:"profiles"`
}

func newLibrary(record Record) profileLibrary {
	return profileLibrary{profileStorageVersion, record.Revision, record.Profile.ID,
		map[string]protocol.Profile{record.Profile.ID: record.Profile}}
}

func decodeLibrary(data []byte) (profileLibrary, error) {
	if len(data) > maxLibraryBytes {
		return profileLibrary{}, errRecordTooLarge
	}
	var header struct {
		StorageVersion *int `json:"storageVersion"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return profileLibrary{}, err
	}
	if header.StorageVersion == nil {
		legacy, err := protocol.DecodeDocument[Record](data, maxRecordBytes)
		if err != nil {
			return profileLibrary{}, err
		}
		if !validRevision(legacy.Revision) {
			return profileLibrary{}, errors.New("invalid saved revision")
		}
		if err := validateStoredProfile(legacy.Profile); err != nil {
			return profileLibrary{}, err
		}
		return newLibrary(legacy), nil
	}
	book, err := protocol.DecodeDocument[profileLibrary](data, maxLibraryBytes)
	if err != nil {
		return profileLibrary{}, err
	}
	if book.StorageVersion != profileStorageVersion || !validRevision(book.Revision) ||
		len(book.Profiles) < 1 || len(book.Profiles) > maxProfiles {
		return profileLibrary{}, errors.New("invalid saved profile library version, revision or size")
	}
	if _, exists := book.Profiles[book.ActiveID]; !exists {
		return profileLibrary{}, errors.New("active profile missing from saved library")
	}
	for id, profile := range book.Profiles {
		if id != profile.ID {
			return profileLibrary{}, errors.New("profile identifier does not match library key")
		}
		if err := validateStoredProfile(profile); err != nil {
			return profileLibrary{}, err
		}
	}
	return book, nil
}

func validateStoredProfile(profile protocol.Profile) error {
	if err := protocol.Validate(profile); err != nil {
		return fmt.Errorf("%w: %v", errInvalidProfile, err)
	}
	// Match the historical limit at the shortest revision. The 512-byte
	// wire reserve covers the envelope and any additional revision digits.
	record, err := json.Marshal(Record{1, profile})
	if err != nil {
		return err
	}
	if len(record) > maxRecordBytes {
		return errRecordTooLarge
	}
	return nil
}

func validRevision(revision uint64) bool {
	return revision > 0 && revision <= maxRevision
}

func (book profileLibrary) active() Record {
	return Record{book.Revision, book.Profiles[book.ActiveID]}
}

func (book profileLibrary) next() profileLibrary {
	book.Revision++
	book.Profiles = maps.Clone(book.Profiles)
	return book
}

func (s *Store) checkRevision(revision uint64) error {
	if revision != s.library.Revision {
		return errConflict
	}
	if revision == maxRevision {
		return errors.New("profile revision limit reached")
	}
	return nil
}

func (s *Store) commit(book profileLibrary) (Record, error) {
	data, err := json.Marshal(book)
	if err != nil {
		return Record{}, err
	}
	if len(data) > maxLibraryBytes {
		return Record{}, errRecordTooLarge
	}
	if err := writeRecord(s.path, data); err != nil {
		return Record{}, err
	}
	s.library = book
	return book.active(), nil
}

func (s *Store) ListProfiles() ProfileCatalog {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profileCatalogLocked()
}

func (s *Store) snapshotAndCatalog(includeCatalog bool) (Record, *ProfileCatalog) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record := s.library.active()
	if !includeCatalog {
		return record, nil
	}
	catalog := s.profileCatalogLocked()
	return record, &catalog
}

func (s *Store) profileCatalogLocked() ProfileCatalog {
	summary := ProfileCatalog{s.library.Revision, s.library.ActiveID, make([]ProfileSummary, 0, len(s.library.Profiles))}
	for _, id := range slices.Sorted(maps.Keys(s.library.Profiles)) {
		summary.Profiles = append(summary.Profiles, ProfileSummary{id, s.library.Profiles[id].Title})
	}
	return summary
}

func (s *Store) ActivateProfile(revision uint64, id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkRevision(revision); err != nil {
		return Record{}, err
	}
	if _, exists := s.library.Profiles[id]; !exists {
		return Record{}, errProfileMissing
	}
	if s.library.ActiveID == id {
		return s.library.active(), nil
	}
	next := s.library.next()
	next.ActiveID = id
	return s.commit(next)
}

func (s *Store) DeleteProfile(revision uint64, id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkRevision(revision); err != nil {
		return Record{}, err
	}
	if s.library.ActiveID == id {
		return Record{}, errActiveProfile
	}
	if _, exists := s.library.Profiles[id]; !exists {
		return Record{}, errProfileMissing
	}
	next := s.library.next()
	delete(next.Profiles, id)
	return s.commit(next)
}
