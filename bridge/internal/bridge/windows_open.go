package bridge

import (
	"net/url"
	"strings"
	"unicode"
)

const maxOpenURLBytes = 2048

func validWindowsOpenTarget(path, webURL *string) bool {
	if (path == nil) == (webURL == nil) {
		return false
	}
	if path != nil {
		return validWindowsOpenPath(*path)
	}
	return validWindowsOpenURL(*webURL)
}

func validWindowsOpenPath(path string) bool {
	if len(path) > 3 {
		path = strings.TrimSuffix(path, `\`)
	}
	return validWindowsActionPath(path)
}

func validWindowsOpenURL(value string) bool {
	if len(value) > maxOpenURLBytes || !validActionText(value, maxOpenURLBytes) ||
		strings.ContainsAny(value, `"\`) || strings.ContainsFunc(value, unicode.IsSpace) {
		return false
	}
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") &&
		parsed.Opaque == "" && parsed.Hostname() != "" && parsed.User == nil
}
