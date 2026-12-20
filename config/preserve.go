package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
)

// Saving must not erase keys this build does not know, such as a section added
// by a newer build. Fields known to the type being written are authoritative;
// every other key in the existing file is carried over with its value as is.

// preserve returns newJSON, the encoding of a value of type t, with the keys of
// the file at path that t does not know. A missing or empty file adds nothing.
// Errors never include file content.
func preserve(path string, newJSON []byte, t reflect.Type) ([]byte, error) {
	old, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return newJSON, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read existing config: %w", err)
	}
	if len(old) == 0 {
		return newJSON, nil
	}
	// Refuse to overwrite what cannot be read back: it may hold settings the
	// user can still repair by hand.
	trimmed := bytes.TrimSpace(old)
	if !json.Valid(old) || (trimmed[0] != '{' && string(trimmed) != "null") {
		return nil, fmt.Errorf("existing config %s is not a JSON object, not overwriting it", path)
	}
	return merge(newJSON, old, t)
}

// merge adds to newJSON, the encoding of a value of type t, the keys of oldJSON
// that t does not know, at every level of nesting. Where the two do not have the
// same shape, newJSON is returned unchanged.
func merge(newJSON, oldJSON []byte, t reflect.Type) ([]byte, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	// A type that encodes itself has no fields to match by tag.
	marshaler := reflect.TypeFor[json.Marshaler]()
	if t.Implements(marshaler) || reflect.PointerTo(t).Implements(marshaler) {
		return newJSON, nil
	}
	switch t.Kind() {
	case reflect.Struct:
		return mergeObject(newJSON, oldJSON, t)
	case reflect.Slice, reflect.Array:
		return mergeList(newJSON, oldJSON, t.Elem())
	}
	return newJSON, nil
}

type member struct {
	key   string
	value json.RawMessage
}

// members splits a JSON object, keeping the order of its keys. It reports false
// if data is not an object.
func members(data []byte) ([]member, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	var out []member
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, ok := tok.(string)
		if !ok {
			return nil, false
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, false
		}
		out = append(out, member{key, value})
	}
	if _, err := dec.Token(); err != nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	return out, true
}

// find returns the value of key. Like encoding/json it ignores case, and the
// last of several matches wins.
func find(ms []member, key string) (json.RawMessage, bool) {
	for i := len(ms) - 1; i >= 0; i-- {
		if strings.EqualFold(ms[i].key, key) {
			return ms[i].value, true
		}
	}
	return nil, false
}

// jsonFields maps the JSON names of the fields of struct type t to their types.
func jsonFields(t reflect.Type) map[string]reflect.Type {
	fields := map[string]reflect.Type{}
	for _, f := range reflect.VisibleFields(t) {
		tag := f.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		embedded := f.Anonymous && name == ""
		if tag == "-" || embedded || !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields[name] = f.Type
	}
	return fields
}

func mergeObject(newJSON, oldJSON []byte, t reflect.Type) ([]byte, error) {
	now, ok := members(newJSON)
	if !ok {
		return newJSON, nil
	}
	old, ok := members(oldJSON)
	if !ok {
		return newJSON, nil
	}
	fields := jsonFields(t)

	for i, m := range now {
		ft, known := fields[m.key]
		if !known {
			continue
		}
		prev, ok := find(old, m.key)
		if !ok {
			continue
		}
		value, err := merge(m.value, prev, ft)
		if err != nil {
			return nil, err
		}
		now[i].value = value
	}

	for _, m := range old {
		known := false
		for name := range fields {
			// Ignoring case, or "Theme" would be kept and then shadow "theme".
			if strings.EqualFold(m.key, name) {
				known = true
				break
			}
		}
		if !known {
			now = append(now, m)
		}
	}

	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range now {
		key, err := json.Marshal(m.key)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// mergeList matches the entries of two lists by their "email" key, never by
// position, so that one account cannot inherit the keys of another. Entries
// that cannot be matched that way are left as written.
func mergeList(newJSON, oldJSON []byte, elem reflect.Type) ([]byte, error) {
	var now, old []json.RawMessage
	if json.Unmarshal(newJSON, &now) != nil || json.Unmarshal(oldJSON, &old) != nil || now == nil {
		return newJSON, nil
	}
	// Repeated emails pair up in order.
	byEmail := map[string][]json.RawMessage{}
	for _, entry := range old {
		if email := emailOf(entry); email != "" {
			byEmail[email] = append(byEmail[email], entry)
		}
	}
	for i, entry := range now {
		email := emailOf(entry)
		matches := byEmail[email]
		if len(matches) == 0 {
			continue
		}
		byEmail[email] = matches[1:]
		value, err := merge(entry, matches[0], elem)
		if err != nil {
			return nil, err
		}
		now[i] = value
	}
	return json.Marshal(now)
}

func emailOf(entry json.RawMessage) string {
	ms, ok := members(entry)
	if !ok {
		return ""
	}
	raw, ok := find(ms, "email")
	if !ok {
		return ""
	}
	var email string
	if json.Unmarshal(raw, &email) != nil {
		return ""
	}
	return Normalize(email)
}
