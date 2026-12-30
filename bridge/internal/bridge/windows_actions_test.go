package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestRegisterLocalWindowsFileActions(t *testing.T) {
	catalog := filepath.Join(t.TempDir(), "actions.json")
	app := WindowsFileAction{ID: "app.notes", Label: "Заметки", Kind: "application", Path: `C:\Programs\Notes.exe`, Args: []string{"A & B"}}
	script := WindowsFileAction{ID: "script.report", Label: "Отчёт", Kind: "script", Path: `D:\Scripts\report.ps1`}
	if err := addWindowsFileAction(catalog, app); err != nil {
		t.Fatal(err)
	}
	if err := addWindowsFileAction(catalog, script); err != nil {
		t.Fatal(err)
	}
	entries, err := loadWindowsActions(catalog, false)
	if err != nil || len(entries) != 2 || entries[0].ID != app.ID || !slices.Equal(entries[0].Args, app.Args) ||
		entries[1].ID != script.ID || *entries[1].Path != script.Path {
		t.Fatalf("unexpected catalog: %+v, %v", entries, err)
	}
	original, err := os.ReadFile(catalog)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []WindowsFileAction{
		app,
		{ID: "app.shell", Label: "Shell", Kind: "application", Path: `C:\Windows\System32\cmd.exe`},
		{ID: "script.relative", Label: "Relative", Kind: "script", Path: "report.ps1"},
	} {
		if err := addWindowsFileAction(catalog, invalid); err == nil {
			t.Fatalf("accepted invalid or duplicate ID %q", invalid.ID)
		}
		if current, err := os.ReadFile(catalog); err != nil || string(current) != string(original) {
			t.Fatalf("rejected update modified the catalog: %v", err)
		}
	}
}

func TestWindowsActionCatalogAllowsOnlyValidatedLocalEntries(t *testing.T) {
	const application = `{"id":"open.app","label":"Моё приложение","kind":"application","path":"C:\\Program Files\\Pocket App\\app.exe","args":["--page","A & B"]}`
	const script = `{"id":"run.script","label":"Скрипт","kind":"script","path":"D:\\Scripts and Tools\\hello.ps1"}`
	wrap := func(entries string) string { return `{"actions":[` + entries + `]}` }
	valid := wrap(application + "," + script)
	cases := map[string]string{
		"duplicate action":     wrap(application + "," + application),
		"duplicate field":      strings.Replace(valid, `"id":"open.app"`, `"id":"open.app","id":"open.app"`, 1),
		"unknown field":        strings.Replace(valid, `"id":`, `"command":"","id":`, 1),
		"wrong case":           strings.Replace(valid, `"id":`, `"ID":`, 1),
		"invalid id":           strings.Replace(valid, "open.app", "open;app", 1),
		"empty label":          strings.Replace(valid, "Моё приложение", "", 1),
		"non-printable label":  strings.Replace(valid, "Моё приложение", `Title\u202E`, 1),
		"too long label":       strings.Replace(valid, "Моё приложение", strings.Repeat("x", 81), 1),
		"relative executable":  strings.Replace(valid, `C:\\Program Files\\Pocket App\\app.exe`, "app.exe", 1),
		"drive relative":       strings.Replace(valid, `C:\\Program Files\\Pocket App\\app.exe`, "C:app.exe", 1),
		"network executable":   strings.Replace(valid, `C:\\Program Files\\Pocket App\\app.exe`, `\\\\host\\share\\app.exe`, 1),
		"traversal":            strings.Replace(valid, "Pocket App", "..", 1),
		"alternate stream":     strings.Replace(valid, "app.exe", "app.exe:evil.exe", 1),
		"special device":       strings.Replace(valid, "app.exe", "NUL.exe", 1),
		"encoding control":     strings.Replace(valid, "app.exe", `app\u0000.exe`, 1),
		"overlong UTF-16 path": strings.Replace(valid, "Pocket App", strings.Repeat("𐐀", 129), 1),
		"not exe":              strings.Replace(valid, "app.exe", "app.cmd", 1),
		"shell":                strings.Replace(valid, "app.exe", "cmd.exe", 1),
		"unsupported script":   strings.Replace(valid, "hello.ps1", "hello.vbs", 1),
		"invalid script arg":   strings.Replace(valid, `hello.ps1"`, `hello.ps1","args":["a\u0000b"]`, 1),
		"unsupported kind":     strings.Replace(valid, "application", "diagnostic", 1),
		"invalid argument":     strings.Replace(valid, "A & B", `A\u0000B`, 1),
		"oversize catalog":     valid + strings.Repeat(" ", 64*1024),
		"oversize entry count": `{"actions":[` + strings.TrimSuffix(strings.Repeat(application+",", 65), ",") + `]}`,
		"multiple values":      valid + valid,
		"null array":           `{"actions":null}`,
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseWindowsActions([]byte(data)); err == nil {
				t.Fatalf("accepted invalid catalog: %.100s", data)
			}
		})
	}
	config, err := parseWindowsActions([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if len(config) != 2 || config[0].Args[1] != "A & B" || config[1].Path == nil || *config[1].Path != `D:\Scripts and Tools\hello.ps1` {
		t.Fatalf("unexpected parsed actions: %+v", config)
	}
}

func TestWindowsActionCatalogValidatesMacroSteps(t *testing.T) {
	const application = `{"id":"open.app","label":"Open app","kind":"application","path":"C:\\Pocket32\\app.exe"}`
	const script = `{"id":"run.script","label":"Run script","kind":"script","path":"C:\\Pocket32\\step.ps1"}`
	const macro = `{"id":"sequence","label":"Sequence","kind":"macro"`
	const leaf = `{"action":"open.app"}`
	const maxDelay = `{"delayMs":5000}`
	wrap := func(action string) string { return `{"actions":[` + action + `,` + application + `,` + script + `]}` }
	withSteps := func(steps string) string { return macro + `,"steps":[` + steps + `]}` }
	valid := withSteps(strings.Join([]string{leaf, maxDelay, `{"action":"run.script"}`, maxDelay, leaf, leaf, leaf, leaf}, ","))
	cases := map[string]string{
		"missing steps":           macro + `}`,
		"null steps":              macro + `,"steps":null}`,
		"empty steps":             withSteps(""),
		"too many steps":          withSteps(leaf + strings.Repeat(","+leaf, 8)),
		"missing reference":       withSteps(`{"action":"missing"}`),
		"bad reference":           withSteps(`{"action":"open;app"}`),
		"self reference":          withSteps(`{"action":"sequence"}`),
		"nested macro":            withSteps(leaf) + `,{"id":"other","label":"Other","kind":"macro","steps":[{"action":"sequence"}]}`,
		"inline executable":       withSteps(`{"path":"C:\\Pocket32\\app.exe"}`),
		"inline argument":         withSteps(`{"action":"open.app","args":[]}`),
		"extra macro field":       macro + `,"steps":[` + leaf + `],"command":"start"}`,
		"macro path":              macro + `,"steps":[` + leaf + `],"path":""}`,
		"macro arguments":         macro + `,"steps":[` + leaf + `],"args":[]}`,
		"empty step":              withSteps(`{}`),
		"bare step":               withSteps(`"open.app"`),
		"null step":               withSteps(`null`),
		"duplicate macro field":   macro + `,"steps":[` + leaf + `],"steps":[` + leaf + `]}`,
		"duplicate step field":    withSteps(`{"action":"open.app","action":"open.app"}`),
		"wrong case":              withSteps(`{"Action":"open.app"}`),
		"both step fields":        withSteps(`{"action":"open.app","delayMs":1}`),
		"empty extra step field":  withSteps(`{"action":"open.app","delayMs":0}`),
		"null field":              withSteps(`{"action":null,"delayMs":1}`),
		"zero delay":              withSteps(`{"delayMs":0}`),
		"negative delay":          withSteps(`{"delayMs":-1}`),
		"excessive step delay":    withSteps(`{"delayMs":5001}`),
		"excessive total delay":   withSteps(maxDelay + `,` + maxDelay + `,{"delayMs":1}`),
		"fractional delay":        withSteps(`{"delayMs":0.5}`),
		"quoted delay":            withSteps(`{"delayMs":"1"}`),
		"steps on an application": strings.TrimSuffix(application, `}`) + `,"steps":[]}`,
		"steps on a script":       strings.TrimSuffix(script, `}`) + `,"steps":[` + leaf + `]}`,
	}
	if actions, err := parseWindowsActions([]byte(wrap(valid))); err != nil || len(actions) != 3 || actions[0].ID != "sequence" {
		t.Fatalf("rejected valid macro at the inclusive limits with forward references: %v", err)
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseWindowsActions([]byte(wrap(data))); err == nil {
				t.Fatal("accepted invalid macro")
			}
		})
	}
}

func TestWindowsMacroRunsAllowlistedStepsInOrder(t *testing.T) {
	actions := windowsMacroTestCatalog(t, `{"action":"run.script"},{"delayMs":500},{"action":"open.app"}`)
	synctest.Test(t, func(t *testing.T) {
		started := time.Now()
		var calls []string
		var times []time.Duration
		result, err := executeWindowsAction(actions, "sequence", func(ctx context.Context, action windowsActionConfig) (ActionResult, error) {
			calls = append(calls, action.ID)
			times = append(times, time.Since(started))
			deadline, ok := ctx.Deadline()
			if !ok || deadline.Sub(started) != 30*time.Second {
				t.Fatalf("macro did not share one 30-second deadline: %v, %v", deadline, ok)
			}
			if action.Kind == "script" {
				time.Sleep(time.Second)
			}
			return ActionResult{action.ID, "private leaf result"}, nil
		})
		if err != nil || result.ID != "sequence" || result.Message == "private leaf result" {
			t.Fatalf("unexpected macro result: %+v, %v", result, err)
		}
		if !slices.Equal(calls, []string{"run.script", "open.app"}) || !slices.Equal(times, []time.Duration{0, 1500 * time.Millisecond}) {
			t.Fatalf("unexpected sequence and timing: %v at %v", calls, times)
		}
	})
}

func TestWindowsMacroStopsAtFirstFailure(t *testing.T) {
	actions := windowsMacroTestCatalog(t, `{"action":"run.script"},{"action":"open.app"}`)
	leafFailure := errors.New("failed test script")
	var calls []string
	result, err := executeWindowsAction(actions, "sequence", func(_ context.Context, action windowsActionConfig) (ActionResult, error) {
		calls = append(calls, action.ID)
		return ActionResult{}, leafFailure
	})
	if !errors.Is(err, leafFailure) || result != (ActionResult{}) || !slices.Equal(calls, []string{"run.script"}) {
		t.Fatalf("macro did not stop on leaf failure: %+v, %v, %v", result, err, calls)
	}
}

func TestWindowsMacroDeadlineStopsRunningStepAndPendingDelay(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps string
		block func(context.Context) error
	}{
		{"running step", `{"delayMs":5000},{"action":"run.script"},{"action":"open.app"}`, func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}},
		{"pending delay", `{"action":"run.script"},{"delayMs":5000},{"action":"open.app"}`, func(context.Context) error {
			time.Sleep(29 * time.Second)
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actions := windowsMacroTestCatalog(t, tc.steps)
			synctest.Test(t, func(t *testing.T) {
				started := time.Now()
				var calls []string
				result, err := executeWindowsAction(actions, "sequence", func(ctx context.Context, action windowsActionConfig) (ActionResult, error) {
					calls = append(calls, action.ID)
					return ActionResult{}, tc.block(ctx)
				})
				if !errors.Is(err, context.DeadlineExceeded) || result != (ActionResult{}) || time.Since(started) != 30*time.Second || !slices.Equal(calls, []string{"run.script"}) {
					t.Fatalf("macro did not stop at deadline: %+v, %v, %v at %v", result, err, calls, time.Since(started))
				}
			})
		})
	}
}

func windowsMacroTestCatalog(t *testing.T, steps string) map[string]windowsActionConfig {
	t.Helper()
	catalog := `{"actions":[
		{"id":"sequence","label":"Sequence","kind":"macro","steps":[` + steps + `]},
		{"id":"open.app","label":"Open app","kind":"application","path":"C:\\Pocket32\\app.exe"},
		{"id":"run.script","label":"Run script","kind":"script","path":"C:\\Pocket32\\step.ps1"}
	]}`
	entries, err := parseWindowsActions([]byte(catalog))
	if err != nil {
		t.Fatal(err)
	}
	actions := make(map[string]windowsActionConfig, len(entries))
	for _, action := range entries {
		actions[action.ID] = action
	}
	return actions
}

func TestWindowsActionFileMissingDefaultIsOptional(t *testing.T) {
	path := filepath.Join(t.TempDir(), "actions.json")
	if actions, err := loadWindowsActions(path, true); err != nil || len(actions) != 0 {
		t.Fatalf("missing default file: got %v, %v", actions, err)
	}
	if _, err := loadWindowsActions(path, false); err == nil {
		t.Fatal("explicit missing file was accepted")
	}
	if err := os.WriteFile(path, []byte(`{"actions":[{"id":"too.big","label":"Testing","kind":"application","path":`+
		fmt.Sprintf("%q", `C:\App\good.exe`)+`}]}`+strings.Repeat(" ", 64*1024)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadWindowsActions(path, true); err == nil {
		t.Fatal("overlarge default file was accepted")
	}
}
