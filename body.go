// Copyright 2026 Company.info B.V.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package reqbind

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

// Errors for a body that cannot be read. Check them with errors.Is.
var (
	// ErrEmptyBody means the body is empty or only whitespace.
	ErrEmptyBody = errors.New("reqbind: request body is empty")

	// ErrInvalidJSON means the body is not a single valid JSON value.
	ErrInvalidJSON = errors.New("reqbind: request body is not valid JSON")

	// ErrBodyTooLarge means the request body is larger than Config.MaxBodyBytes.
	ErrBodyTooLarge = errors.New("reqbind: request body is too large")
)

// Violation tags for values that fail before validation runs.
const (
	typeTag    = "type"
	unknownTag = "unknown"
)

// unknownFieldPrefix starts encoding/json's unknown-field error, which has no typed error.
const unknownFieldPrefix = "json: unknown field "

var jsonUnmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()

// readBody reads the request body for Bind, honouring MaxBodyBytes and RestoreBody.
func readBody(r *http.Request, s decodeSettings) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}

	var src io.Reader = r.Body
	if s.maxBodyBytes > 0 {
		src = http.MaxBytesReader(nil, r.Body, s.maxBodyBytes)
	}

	body, err := io.ReadAll(src)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, fmt.Errorf("%w: %w", ErrBodyTooLarge, err)
		}
		return nil, fmt.Errorf("read body: %w", err)
	}

	if s.restoreBody {
		r.Body = io.NopCloser(bytes.NewReader(body))
	}

	return body, nil
}

// decodeBody decodes the body into a goReq:"body" field. The field is only set on success.
func decodeBody(body []byte, field reflect.Value, emptyIsZero bool, s decodeSettings) ([]ValidationError, error) {
	t := field.Type()
	isPtr := t.Kind() == reflect.Ptr
	if isPtr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil, errors.New("decode body: container must be a struct or a pointer to a struct")
	}

	// Decode over the defaults already in the field, so a member the body leaves out keeps its
	// default: with default:"nl-NL" on Locale, {"name":"x"} gives Locale "nl-NL".
	value := reflect.New(t)
	if !isPtr {
		value.Elem().Set(field)
	} else if !field.IsNil() {
		value.Elem().Set(field.Elem())
	}
	if len(bytes.Trim(body, " \t\r\n")) == 0 {
		if !emptyIsZero {
			return nil, fmt.Errorf("decode body: %w", ErrEmptyBody)
		}
	} else {
		violations, err := unmarshalBody(body, value.Interface(), t, s)
		if err != nil || len(violations) > 0 {
			return violations, err
		}
	}

	switch {
	case !isPtr:
		field.Set(value.Elem())
	case field.IsNil():
		field.Set(value)
	default:
		field.Elem().Set(value.Elem())
	}

	return nil, nil
}

// unmarshalBody is used by decodeBody; it turns JSON errors into violations or errors.
func unmarshalBody(body []byte, target any, t reflect.Type, s decodeSettings) ([]ValidationError, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if s.disallowUnknownFields {
		dec.DisallowUnknownFields()
	}

	err := dec.Decode(target)

	// A json.Decoder reports a truncated document as io.ErrUnexpectedEOF, not as a SyntaxError.
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("%w: %w", ErrInvalidJSON, err)
	}

	// Trailing data makes the whole body invalid, so check it before type errors.
	if _, tokErr := dec.Token(); !errors.Is(tokErr, io.EOF) {
		if tokErr == nil {
			tokErr = errors.New("unexpected data after the top-level value")
		}
		return nil, fmt.Errorf("%w: %w", ErrInvalidJSON, tokErr)
	}

	if err == nil {
		return nil, nil
	}

	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		tokens := typeErrorTokens(t, typeErr.Field, typeErr.Type, typeErrorPathsIndexed())
		return []ValidationError{bodyViolation(typeTag, tokens, leaf(tokens), typeErr.Type, s.detailFunc)}, nil
	}

	if name, ok := unknownFieldName(err); ok {
		// If the member is not found, the pointer is left out.
		tokens, _ := unknownMemberTokens(body, t, name)
		return []ValidationError{bodyViolation(unknownTag, tokens, name, nil, s.detailFunc)}, nil
	}

	return nil, fmt.Errorf("decode body: %w", err)
}

// bodyViolation builds the violation for a body member encoding/json rejected.
func bodyViolation(tag string, tokens []string, field string, t reflect.Type, detailFunc func(ValidationError) string) ValidationError {
	loc := fieldLocation{container: BodyTag, tokens: tokens, typ: t}
	e := ValidationError{Tag: tag, Field: field}
	e.Source.Pointer = loc.pointer()
	e.Detail = composeDetailText(loc, tag)
	if detailFunc != nil {
		e.Detail = detailFunc(e)
	}
	return e
}

func leaf(tokens []string) string {
	if len(tokens) == 0 {
		return ""
	}
	return tokens[len(tokens)-1]
}

// typeErrorPathsIndexed reports whether json.UnmarshalTypeError.Field has slice indexes, e.g.
// "items.0.n" (Go 1.27+) instead of "items.n".
var typeErrorPathsIndexed = sync.OnceValue(func() bool {
	var probe struct {
		S []struct {
			N int `json:"n"`
		} `json:"s"`
	}
	var typeErr *json.UnmarshalTypeError
	err := json.Unmarshal([]byte(`{"s":[{"n":""}]}`), &probe)
	return errors.As(err, &typeErr) && typeErr.Field == "s.0.n"
})

// pointerUnescaper turns "a~1b~0c" back into "a/b~c".
var pointerUnescaper = strings.NewReplacer("~1", "/", "~0", "~")

// typeErrorTokens builds the JSON pointer tokens for a wrong-typed body member, from the
// json.UnmarshalTypeError that encoding/json returned for it.
func typeErrorTokens(t reflect.Type, field string, failed reflect.Type, indexed bool) []string {
	tokens, _ := walkTypeErrorField(t, strings.TrimPrefix(field, "."), failed, indexed)
	return tokens
}

// walkTypeErrorField is used by typeErrorTokens, e.g. "items.0.n" becomes ["items", "0", "n"].
// ok is false when the path does not fit t.
func walkTypeErrorField(t reflect.Type, rest string, failed reflect.Type, indexed bool) (tokens []string, ok bool) {
	for rest != "" {
		t = derefType(t)
		switch t.Kind() {
		case reflect.Slice, reflect.Array:
			t = t.Elem()
			if !indexed {
				continue
			}
			index, after, _ := strings.Cut(rest, ".")
			if !isIndex(index) {
				return append(tokens, splitTypeErrorField(rest, indexed)...), false
			}
			tokens = append(tokens, index)
			rest = after
		case reflect.Map:
			if !indexed {
				return tokens, true
			}
			key, keyTokens, found := splitMapKey(t.Elem(), rest, failed)
			if !found {
				return tokens, true
			}
			return append(append(tokens, key), keyTokens...), true
		case reflect.Struct:
			name, ft, emit, matched := matchFieldPrefix(t, rest, indexed)
			if !matched {
				return append(tokens, splitTypeErrorField(rest, indexed)...), false
			}
			if emit {
				tokens = append(tokens, name)
			}
			rest = strings.TrimPrefix(rest[len(fieldSegment(name, indexed)):], ".")
			t = ft
		default:
			return append(tokens, splitTypeErrorField(rest, indexed)...), false
		}
	}
	return tokens, failed == nil || derefType(t) == derefType(failed)
}

// splitMapKey splits a map key off rest, since keys may contain ".", e.g. for the key "a.b",
// "a.b.n" becomes "a.b" and ["n"].
func splitMapKey(elem reflect.Type, rest string, failed reflect.Type) (key string, tokens []string, found bool) {
	if failed == nil {
		return "", nil, false
	}
	matches := 0
	for i := 0; i <= len(rest); i++ {
		if i < len(rest) && rest[i] != '.' {
			continue
		}
		remainder := ""
		if i < len(rest) {
			remainder = rest[i+1:]
		}
		if sub, ok := walkTypeErrorField(elem, remainder, failed, true); ok {
			key, tokens = pointerUnescaper.Replace(rest[:i]), sub
			matches++
		}
	}
	if matches != 1 {
		return "", nil, false
	}
	return key, tokens, true
}

// splitTypeErrorField is the fallback when Field does not fit the type: split it on ".".
func splitTypeErrorField(rest string, indexed bool) []string {
	parts := strings.Split(rest, ".")
	if indexed {
		for i, p := range parts {
			parts[i] = pointerUnescaper.Replace(p)
		}
	}
	return parts
}

// fieldSegment is how a json name appears in UnmarshalTypeError.Field.
func fieldSegment(name string, indexed bool) string {
	if indexed {
		return pointerEscaper.Replace(name)
	}
	return name
}

func isIndex(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// matchFieldPrefix finds the struct field at the start of rest, e.g. "a.b.n" matches the json
// name "a.b" when t has it.
func matchFieldPrefix(t reflect.Type, rest string, indexed bool) (name string, ft reflect.Type, emit bool, ok bool) {
	longest := 0
	for _, f := range jsonFields(t) {
		segment := fieldSegment(f.name, indexed)
		if len(segment) > longest && hasSegmentPrefix(rest, segment) {
			name, ft, ok, longest = f.name, f.typ, true, len(segment)
		}
	}
	if ok || indexed {
		return name, ft, ok, ok
	}
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.Anonymous && tagName(sf, JSONTag) == "" && hasSegmentPrefix(rest, sf.Name) {
			return sf.Name, sf.Type, false, true
		}
	}
	return "", nil, false, false
}

func hasSegmentPrefix(s, segment string) bool {
	return s == segment || strings.HasPrefix(s, segment+".")
}

// unknownFieldName gets the member name from encoding/json's unknown-field error.
func unknownFieldName(err error) (string, bool) {
	quoted, ok := strings.CutPrefix(err.Error(), unknownFieldPrefix)
	if !ok {
		return "", false
	}
	name, uerr := strconv.Unquote(quoted)
	return name, uerr == nil
}

// unknownMemberTokens finds where an unknown member sits, e.g. "zz" → ["items", "1", "zz"].
func unknownMemberTokens(body []byte, t reflect.Type, name string) ([]string, bool) {
	return findUnknownMember(json.NewDecoder(bytes.NewReader(body)), t, name)
}

// findUnknownMember is used by unknownMemberTokens. A nil t skips the value.
func findUnknownMember(dec *json.Decoder, t reflect.Type, name string) ([]string, bool) {
	tok, err := dec.Token()
	if err != nil {
		return nil, false
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil, false
	}

	if t != nil {
		t = derefType(t)
		if reflect.PointerTo(t).Implements(jsonUnmarshalerType) {
			t = nil
		}
	}

	switch delim {
	case '{':
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, false
			}
			key, _ := keyTok.(string)
			var child reflect.Type
			if t != nil {
				switch t.Kind() {
				case reflect.Struct:
					ft, known := lookupJSONField(t, key)
					if !known && key == name {
						return []string{key}, true
					}
					child = ft
				case reflect.Map:
					child = t.Elem()
				}
			}
			if tokens, found := findUnknownMember(dec, child, name); found {
				return append([]string{key}, tokens...), true
			}
		}
	case '[':
		var elem reflect.Type
		if t != nil && (t.Kind() == reflect.Slice || t.Kind() == reflect.Array) {
			elem = t.Elem()
		}
		for i := 0; dec.More(); i++ {
			if tokens, found := findUnknownMember(dec, elem, name); found {
				return append([]string{strconv.Itoa(i)}, tokens...), true
			}
		}
	}

	if _, err := dec.Token(); err != nil {
		return nil, false
	}
	return nil, false
}

// jsonField is a body member name and the Go type it decodes into.
type jsonField struct {
	name string
	typ  reflect.Type
}

// jsonFields lists the json member names of struct t, including those of embedded structs.
func jsonFields(t reflect.Type) []jsonField {
	var fields []jsonField
	visited := map[reflect.Type]bool{t: true}
	for current := []reflect.Type{t}; len(current) > 0; {
		var next []reflect.Type
		for _, st := range current {
			for i := 0; i < st.NumField(); i++ {
				sf := st.Field(i)
				if sf.Tag.Get(JSONTag) == "-" {
					continue
				}
				name := tagName(sf, JSONTag)
				if sf.Anonymous {
					if ft := derefType(sf.Type); name == "" && ft.Kind() == reflect.Struct {
						if !visited[ft] {
							visited[ft] = true
							next = append(next, ft)
						}
						continue
					}
				}
				if !sf.IsExported() {
					continue
				}
				if name == "" {
					name = sf.Name
				}
				fields = append(fields, jsonField{name: name, typ: sf.Type})
			}
		}
		current = next
	}
	return fields
}

// lookupJSONField finds a member like encoding/json: exact name first, then case-insensitive.
func lookupJSONField(t reflect.Type, key string) (reflect.Type, bool) {
	fields := jsonFields(t)
	for _, f := range fields {
		if f.name == key {
			return f.typ, true
		}
	}
	for _, f := range fields {
		if strings.EqualFold(f.name, key) {
			return f.typ, true
		}
	}
	return nil, false
}

func derefType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t
}
