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
)

// Sentinel errors for a body that cannot be decoded at all. They are returned wrapped, so test
// them with errors.Is.
var (
	// ErrEmptyBody means a body container is bound but the request body has no bytes, or only
	// JSON whitespace. BindOptions.EmptyBodyIsZero turns it into the zero value instead.
	ErrEmptyBody = errors.New("reqbind: request body is empty")

	// ErrInvalidJSON means the request body is not one well-formed JSON value: a syntax error, a
	// truncated document, or data after the first value.
	ErrInvalidJSON = errors.New("reqbind: request body is not valid JSON")

	// ErrBodyTooLarge means the request body is larger than Config.MaxBodyBytes.
	ErrBodyTooLarge = errors.New("reqbind: request body is too large")
)

// Validation tags for body members that encoding/json rejects before any rule runs.
const (
	typeTag    = "type"
	unknownTag = "unknown"
)

// encoding/json has no typed error for an unknown member, so its message is the only source of
// the member's name. A test pins the format.
const unknownFieldPrefix = "json: unknown field "

var jsonUnmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()

// readBody reads the whole request body once, honouring the size limit, and puts the bytes back
// on r.Body when the caller asked for it.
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

// decodeBody decodes body into field, a struct or a pointer to a struct. The field is only
// written when decoding succeeds, so a rejected body leaves the target as it was.
func decodeBody(body []byte, field reflect.Value, emptyIsZero bool, s decodeSettings) ([]ValidationError, error) {
	t := field.Type()
	isPtr := t.Kind() == reflect.Ptr
	if isPtr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil, errors.New("decode body: container must be a struct or a pointer to a struct")
	}

	value := reflect.New(t)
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

// unmarshalBody decodes body into target, whose element type is t, and classifies the failure.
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

	// Checked before the type and unknown-member failures: a document with trailing data is
	// unreadable as a whole, whatever its first value contained.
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
		tokens := typeErrorTokens(t, typeErr.Field)
		return []ValidationError{bodyViolation(typeTag, tokens, leaf(tokens), s.detailFunc)}, nil
	}

	if name, ok := unknownFieldName(err); ok {
		// Not finding the member leaves tokens nil, so the pointer is omitted rather than guessed.
		tokens, _ := unknownMemberTokens(body, t, name)
		return []ValidationError{bodyViolation(unknownTag, tokens, name, s.detailFunc)}, nil
	}

	return nil, fmt.Errorf("decode body: %w", err)
}

// bodyViolation builds the ValidationError for a member encoding/json rejected. A nil tokens
// slice leaves the pointer out.
func bodyViolation(tag string, tokens []string, field string, detailFunc func(ValidationError) string) ValidationError {
	e := ValidationError{Tag: tag, Field: field}
	e.Source.Pointer = fieldLocation{container: BodyTag, tokens: tokens}.pointer()
	e.Detail = fmt.Sprintf(fieldErrMsg, e.Source.Pointer, e.Field, tag)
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

// typeErrorTokens turns json.UnmarshalTypeError.Field into pointer tokens. Field joins json names
// with ".", names an embedded struct by its Go name, omits slice indexes and omits map keys, so
// it is resolved against t instead of split blindly: a json name may itself contain ".". The
// pointer stops at a map, because the key is not known and an ancestor pointer is still correct.
// Slice indexes cannot be recovered, so the pointer runs on through them without one.
func typeErrorTokens(t reflect.Type, field string) []string {
	rest := strings.TrimPrefix(field, ".")
	var tokens []string
	for rest != "" {
		t = derefType(t)
		switch t.Kind() {
		case reflect.Slice, reflect.Array:
			t = t.Elem()
		case reflect.Map:
			return tokens
		case reflect.Struct:
			name, ft, emit, ok := matchFieldPrefix(t, rest)
			if !ok {
				return append(tokens, strings.Split(rest, ".")...)
			}
			if emit {
				tokens = append(tokens, name)
			}
			rest = strings.TrimPrefix(rest[len(name):], ".")
			t = ft
		default:
			return append(tokens, strings.Split(rest, ".")...)
		}
	}
	return tokens
}

// matchFieldPrefix finds the field of struct t whose name starts rest: the longest json name,
// or else the Go name of an untagged embedded struct, which contributes no pointer token.
func matchFieldPrefix(t reflect.Type, rest string) (name string, ft reflect.Type, emit bool, ok bool) {
	for _, f := range jsonFields(t) {
		if len(f.name) > len(name) && hasSegmentPrefix(rest, f.name) {
			name, ft, ok = f.name, f.typ, true
		}
	}
	if ok {
		return name, ft, true, true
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

// unknownFieldName extracts the member name from the error json.Decoder returns for an unknown
// member when DisallowUnknownFields is on.
func unknownFieldName(err error) (string, bool) {
	quoted, ok := strings.CutPrefix(err.Error(), unknownFieldPrefix)
	if !ok {
		return "", false
	}
	name, uerr := strconv.Unquote(quoted)
	return name, uerr == nil
}

// unknownMemberTokens finds the first member named name, in document order, that no field of
// its enclosing struct accepts. The error only carries the bare name, so the document is walked
// again alongside t to find where that member sits.
func unknownMemberTokens(body []byte, t reflect.Type, name string) ([]string, bool) {
	return findUnknownMember(json.NewDecoder(bytes.NewReader(body)), t, name)
}

// findUnknownMember consumes the next value from dec. A nil t means the value is skipped: it is
// decoded into something that accepts any member.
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

// jsonField is a member name encoding/json accepts for a struct, with the type it decodes into.
type jsonField struct {
	name string
	typ  reflect.Type
}

// jsonFields lists the member names encoding/json accepts for struct t, flattening untagged
// embedded structs breadth-first so shallower fields come first.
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

// lookupJSONField resolves a member name the way encoding/json does: an exact match first, then
// a case-insensitive one.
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
