package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type WindowsFileAction struct {
	ID, Label, Kind, Path string
	Args                  []string
	Interpreter           *string
}

func DefaultWindowsActionCatalogPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Pocket32", "actions.json"), nil
}

func RegisterWindowsFileAction(catalog string, action WindowsFileAction) error {
	if !supportedWindowsRegistration(action) {
		return errors.New("expected an absolute local .exe, .ps1, .py, .bat or .cmd path for the selected action kind")
	}
	if err := validateWindowsScriptInterpreter(action.Kind, &action.Path, action.Interpreter); err != nil {
		return err
	}
	if err := checkWindowsRegistrationTarget(action); err != nil {
		return err
	}
	return addWindowsFileAction(catalog, action)
}

func supportedWindowsRegistration(action WindowsFileAction) bool {
	return (action.Kind == "application" || action.Kind == "script") && validActionTarget(action.Path, action.Kind)
}

func addWindowsFileAction(path string, action WindowsFileAction) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	locked, err := tryExclusiveFileLock(lock)
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("the local action catalog is being updated")
	}
	existing, err := loadWindowsActions(path, true)
	if err != nil {
		return err
	}
	for _, entry := range existing {
		if entry.ID == action.ID {
			return fmt.Errorf("action ID %q already exists", action.ID)
		}
	}
	data, err := json.MarshalIndent(struct {
		Actions []windowsActionConfig `json:"actions"`
	}{Actions: append(existing, windowsActionConfig{
		ID: action.ID, Label: action.Label, Kind: action.Kind, Path: &action.Path, Args: action.Args, Interpreter: action.Interpreter,
	})}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if _, err := parseWindowsActions(data); err != nil {
		return err
	}
	return writeRecord(path, data)
}
