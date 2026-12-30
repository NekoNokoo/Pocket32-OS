package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	auditMaxBytes = 4 * 1024 * 1024
	auditMaxLine  = 4096
)

type auditEvent struct {
	Version   int       `json:"v"`
	Timestamp time.Time `json:"timestamp"`
	Attempt   string    `json:"attempt"`
	Event     string    `json:"event"`
	Action    string    `json:"action"`
	Route     string    `json:"route"`
	Source    string    `json:"source"`
	Mode      string    `json:"mode"`
}

type actionAudit struct {
	path     string
	maxBytes int64
}

func (a actionAudit) append(event auditEvent) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > auditMaxLine || int64(len(data)) > a.maxBytes {
		return errors.New("audit event exceeds the size limit")
	}
	dir := filepath.Dir(a.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// The lock file stays at one path while data files rotate. Closing the
	// handle releases the operating system lock, including on process exit.
	lock, err := os.OpenFile(a.path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := waitForAuditLock(lock); err != nil {
		return err
	}

	file, size, err := a.openLog(int64(len(data)))
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.WriteAt(data, size); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if size == 0 {
		return syncAuditDirectory(dir)
	}
	return nil
}

func waitForAuditLock(file *os.File) error {
	deadline := time.Now().Add(2 * time.Second)
	for {
		acquired, err := tryExclusiveFileLock(file)
		if err != nil || acquired {
			return err
		}
		if time.Now().After(deadline) {
			return errors.New("audit file is busy")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (a actionAudit) openLog(nextBytes int64) (*os.File, int64, error) {
	file, err := os.OpenFile(a.path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, 0, err
	}
	size, err := recoverAuditTail(file)
	if err != nil {
		file.Close()
		return nil, 0, err
	}
	if size <= a.maxBytes-nextBytes {
		return file, size, nil
	}
	if err := file.Close(); err != nil {
		return nil, 0, err
	}
	if err := replaceRecord(a.path, a.path+".1"); err != nil {
		return nil, 0, fmt.Errorf("rotate action audit: %w", err)
	}
	file, err = os.OpenFile(a.path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	return file, 0, err
}

func recoverAuditTail(file *os.File) (int64, error) {
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, errors.New("audit path is not a regular file")
	}
	size := info.Size()
	if size == 0 {
		return 0, nil
	}
	offset := max(0, size-auditMaxLine)
	var tail [auditMaxLine]byte
	data := tail[:size-offset]
	if _, err := file.ReadAt(data, offset); err != nil {
		return 0, err
	}
	end := bytes.LastIndexByte(data, '\n')
	if end == len(data)-1 {
		return size, nil
	}
	if end == -1 && offset > 0 {
		return 0, errors.New("audit tail exceeds the recoverable record size")
	}
	// Preserve every complete line and discard only a partial final write.
	size = offset + int64(end+1)
	return size, file.Truncate(size)
}
