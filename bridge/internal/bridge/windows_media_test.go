package bridge

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

func TestWindowsMediaCatalogAllowsFixedCommands(t *testing.T) {
	for _, command := range []string{"play_pause", "next", "previous", "stop", "volume_up", "volume_down", "mute"} {
		t.Run(command, func(t *testing.T) {
			data := fmt.Sprintf(`{"actions":[{"id":"player.control","label":"Player control","kind":"media","command":%q}]}`, command)
			if entries, err := parseWindowsActions([]byte(data)); err != nil || len(entries) != 1 || entries[0].Kind != "media" {
				t.Fatalf("rejected allowed media command %q: %v", command, err)
			}
		})
	}
}

func TestWindowsMediaCatalogRejectsArbitraryInputAndCrossKindFields(t *testing.T) {
	const media = `{"id":"player.control","label":"Player control","kind":"media"`
	cases := map[string]string{
		"missing command":     media + `}`,
		"empty command":       media + `,"command":""}`,
		"null command":        media + `,"command":null}`,
		"numeric command":     media + `,"command":179}`,
		"unknown command":     media + `,"command":"play"}`,
		"wrong case":          media + `,"command":"Play_Pause"}`,
		"padded command":      media + `,"command":" play_pause "}`,
		"key combination":     media + `,"command":"ctrl+alt+delete"}`,
		"key field":           media + `,"command":"play_pause","key":"F1"}`,
		"text field":          media + `,"command":"play_pause","text":"example"}`,
		"target window":       media + `,"command":"play_pause","window":42}`,
		"duplicate command":   media + `,"command":"play_pause","command":"mute"}`,
		"executable path":     media + `,"command":"mute","path":"C:\\Pocket32\\app.exe"}`,
		"arguments":           media + `,"command":"mute","args":[]}`,
		"steps":               media + `,"command":"mute","steps":[]}`,
		"application command": `{"id":"open.app","label":"Open","kind":"application","path":"C:\\Pocket32\\app.exe","command":"mute"}`,
		"script command":      `{"id":"run.script","label":"Run script","kind":"script","path":"C:\\Pocket32\\step.ps1","command":"mute"}`,
		"macro command":       media + `,"command":"mute"},{"id":"sequence","label":"Sequence","kind":"macro","steps":[{"action":"player.control"}],"command":"mute"}`,
	}
	for name, entry := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseWindowsActions([]byte(`{"actions":[` + entry + `]}`)); err == nil {
				t.Fatal("accepted invalid media catalog")
			}
		})
	}
}

func TestWindowsMediaCanBeAnAllowlistedMacroStep(t *testing.T) {
	const catalog = `{"actions":[
		{"id":"sequence","label":"Sequence","kind":"macro","steps":[{"action":"player.next"},{"action":"sound.mute"}]},
		{"id":"player.next","label":"Next track","kind":"media","command":"next"},
		{"id":"sound.mute","label":"Mute","kind":"media","command":"mute"}
	]}`
	entries, err := parseWindowsActions([]byte(catalog))
	if err != nil {
		t.Fatal(err)
	}
	actions := make(map[string]windowsActionConfig, len(entries))
	for _, entry := range entries {
		actions[entry.ID] = entry
	}
	var executed []string
	result, err := executeWindowsAction(actions, "sequence", func(_ context.Context, action windowsActionConfig) (ActionResult, error) {
		executed = append(executed, action.ID)
		return ActionResult{ID: action.ID}, nil
	})
	if err != nil || result.ID != "sequence" || !slices.Equal(executed, []string{"player.next", "sound.mute"}) {
		t.Fatalf("wrong media step sequence: %v, result %+v, error %v", executed, result, err)
	}
}
