package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const Version = 1
const MaxMessage = 96 * 1024

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
var rawType = reflect.TypeFor[json.RawMessage]()

type Message struct {
	Version   int             `json:"v"`
	Type      string          `json:"type"`
	RequestID string          `json:"requestId,omitempty"`
	Timestamp string          `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
}

func NewMessage(kind, id string, payload any) Message {
	raw, err := json.Marshal(payload)
	if err != nil {
		panic(err) // All outbound payloads are controlled protocol types.
	}
	return Message{Version, kind, id, time.Now().UTC().Format(time.RFC3339Nano), raw}
}

func ParseMessage(data []byte) (Message, error) {
	m, err := Decode[Message](data)
	if err != nil {
		return m, err
	}
	if m.Version != Version {
		return m, errors.New("unsupported protocol version")
	}
	if !identifier.MatchString(m.Type) || !identifier.MatchString(m.RequestID) || len(m.Payload) == 0 {
		return m, errors.New("type, requestId and payload are required")
	}
	if _, err := time.Parse(time.RFC3339Nano, m.Timestamp); err != nil {
		return m, errors.New("invalid timestamp")
	}
	return m, nil
}

// Decode checks shape before decoding typed values. encoding/json alone accepts
// duplicate object keys and case-insensitive struct fields.
func Decode[T any](data []byte) (T, error) {
	return DecodeDocument[T](data, MaxMessage)
}

// DecodeDocument uses the same strict JSON rules with a limit chosen by the
// caller. Persisted libraries can contain several individual protocol records.
func DecodeDocument[T any](data []byte, maxBytes int) (T, error) {
	var value T
	if len(data) > maxBytes || !utf8.Valid(data) {
		return value, errors.New("invalid JSON encoding or size")
	}
	scanner := json.NewDecoder(bytes.NewReader(data))
	scanner.UseNumber()
	if err := checkValue(scanner, reflect.TypeFor[T](), 0); err != nil {
		return value, err
	}
	if _, err := scanner.Token(); err != io.EOF {
		return value, errors.New("expected a single JSON value")
	}
	return value, json.Unmarshal(data, &value)
}

func checkValue(scanner *json.Decoder, shape reflect.Type, depth int) error {
	if depth > 16 {
		return errors.New("JSON nesting limit exceeded")
	}
	if shape != nil && shape.Kind() == reflect.Pointer {
		shape = shape.Elem()
	}
	if shape == rawType {
		shape = nil
	}
	token, err := scanner.Token()
	if err != nil {
		return err
	}
	if token == nil && shape != nil {
		return errors.New("null is not supported here")
	}
	switch token {
	case json.Delim('{'):
		seen := make(map[string]bool)
		for scanner.More() {
			keyToken, err := scanner.Token()
			if err != nil {
				return err
			}
			key := keyToken.(string)
			if seen[key] {
				return errors.New("duplicate JSON field")
			}
			seen[key] = true
			child, err := fieldShape(shape, key)
			if err != nil {
				return err
			}
			if err := checkValue(scanner, child, depth+1); err != nil {
				return err
			}
		}
		if shape != nil && shape.Kind() == reflect.Struct {
			for i := range shape.NumField() {
				name, option, _ := strings.Cut(shape.Field(i).Tag.Get("json"), ",")
				if option != "omitempty" && !seen[name] {
					return fmt.Errorf("missing JSON field %q", name)
				}
			}
		}
	case json.Delim('['):
		var child reflect.Type
		if shape != nil && (shape.Kind() == reflect.Slice || shape.Kind() == reflect.Array) {
			child = shape.Elem()
		}
		for scanner.More() {
			if err := checkValue(scanner, child, depth+1); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = scanner.Token()
	return err
}

func fieldShape(shape reflect.Type, key string) (reflect.Type, error) {
	if shape == nil {
		return nil, nil
	}
	switch shape.Kind() {
	case reflect.Map:
		return shape.Elem(), nil
	case reflect.Struct:
		for i := range shape.NumField() {
			field := shape.Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == key {
				return field.Type, nil
			}
		}
	}
	return nil, fmt.Errorf("unexpected JSON field %q", key)
}
