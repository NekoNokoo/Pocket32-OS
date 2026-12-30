// Package language reads the optional PC text pack once at startup.
package language

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type Catalog struct {
	Version int               `json:"version"`
	Locale  string            `json:"locale"`
	Strings map[string]string `json:"strings"`
}

var formats = regexp.MustCompile(`%[%sd]?`)
var current = load()

func load() Catalog {
	exe, err := os.Executable()
	if err != nil {
		return Catalog{}
	}
	f, err := os.Open(filepath.Join(filepath.Dir(exe), "Pocket32.en.json"))
	if err != nil {
		return Catalog{}
	}
	defer f.Close()
	return parse(f)
}

func parse(r io.Reader) Catalog {
	const limit = 256 << 10
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	var c Catalog
	if err != nil || len(data) > limit || json.Unmarshal(data, &c) != nil || c.Version != 1 || c.Locale != "en" || len(c.Strings) == 0 {
		return Catalog{}
	}
	for key, value := range c.Strings {
		if value == "" || len(value) > 2048 || strings.ContainsRune(value, 0) || !slices.Equal(formats.FindAllString(key, -1), formats.FindAllString(value, -1)) {
			return Catalog{}
		}
	}
	return c
}

func T(key string) string {
	if s, ok := current.Strings[key]; ok {
		return s
	}
	return key
}

func Write(w io.Writer) error { return json.NewEncoder(w).Encode(current) }
