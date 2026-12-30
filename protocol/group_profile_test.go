package protocol

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func groupedProfileFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/grouped-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestGroupedProfileRoundTrip(t *testing.T) {
	fixture := groupedProfileFixture(t)
	profile, err := Decode[Profile](fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(profile); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	var before, after any
	if err := json.Unmarshal(fixture, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &after); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("round trip changed widget metadata or order: %s", encoded)
	}
}

func TestProfileValidatesGroupsWithinEachPage(t *testing.T) {
	fixture := groupedProfileFixture(t)
	for name, test := range map[string]struct{ group, wantError string }{
		"singleton on first page despite matching group on second": {`"other"`, "at least two widgets"},
		"empty ID":                  {`""`, "invalid group"},
		"invalid characters":        {`"invalid group"`, "invalid group"},
		"ID exceeds length limit":   {`"` + strings.Repeat("a", 65) + `"`, "invalid group"},
		"null group is not omitted": {`null`, "null is not supported"},
	} {
		t.Run(name, func(t *testing.T) {
			input := bytes.Replace(fixture, []byte(`"group": "pair"`), []byte(`"group": `+test.group), 1)
			profile, err := Decode[Profile](input)
			if err == nil {
				err = Validate(profile)
			}
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("expected %q, got %v", test.wantError, err)
			}
		})
	}
}
