package main

import (
	"errors"
	"flag"
	"fmt"

	"pocket32.local/pocket32/bridge/internal/bridge"
)

func runActionAdd(args []string) error {
	flags := flag.NewFlagSet("action-add", flag.ContinueOnError)
	catalog := flags.String("catalog", "", "Windows action catalog (defaults to the user's actions.json)")
	var action bridge.WindowsFileAction
	flags.StringVar(&action.Kind, "kind", "", "application or script")
	flags.StringVar(&action.ID, "id", "", "unique local action ID")
	flags.StringVar(&action.Label, "label", "", "action label in Pocket Studio")
	flags.StringVar(&action.Path, "path", "", "absolute local Windows file path")
	flags.Func("interpreter", "absolute local path to python.exe or python3.exe for a .py script", func(value string) error {
		action.Interpreter = &value
		return nil
	})
	flags.Func("arg", "argument to the application or script (repeatable)", func(value string) error {
		action.Args = append(action.Args, value)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || action.Kind == "" || action.ID == "" || action.Label == "" || action.Path == "" {
		return errors.New("action-add requires --kind, --id, --label and --path")
	}
	if *catalog == "" {
		path, err := bridge.DefaultWindowsActionCatalogPath()
		if err != nil {
			return err
		}
		*catalog = path
	}
	if err := bridge.RegisterWindowsFileAction(*catalog, action); err != nil {
		return err
	}
	fmt.Println("Local action saved. Restart Bridge to use it in Pocket Studio.")
	return nil
}
