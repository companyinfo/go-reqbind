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
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// pointerEscaper escapes a JSON pointer token: "a/b~c" becomes "a~1b~0c".
var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

// fieldLocation is where a violation sits in the request; it fills ValidationError.Source.
type fieldLocation struct {
	container string
	tokens    []string
	// field fills ValidationError.Field.
	field string
	// typ is the Go type the value had to convert to. A type violation's Detail uses it to say what
	// the client should have sent, e.g. "must be an integer".
	typ reflect.Type
}

// pointer renders the location as a JSON pointer, e.g. "/items/0/name".
func (l fieldLocation) pointer() string {
	var sb strings.Builder
	for _, t := range l.tokens {
		sb.WriteByte('/')
		sb.WriteString(pointerEscaper.Replace(t))
	}
	return sb.String()
}

// parameter renders the location as a query key, e.g. "filter[entityId]".
func (l fieldLocation) parameter() string {
	if len(l.tokens) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(l.tokens[0])
	for _, t := range l.tokens[1:] {
		sb.WriteByte('[')
		sb.WriteString(t)
		sb.WriteByte(']')
	}
	return sb.String()
}

// locateField finds where a validator error sits in the request, e.g. the namespace
// "Req.Body.Items[0].Name" becomes the body pointer "/items/0/name".
func locateField(input any, structNamespace string, names queryNames) (fieldLocation, error) {
	v := reflect.ValueOf(input)
	for v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return fieldLocation{}, fmt.Errorf("cannot resolve %q: nil input", structNamespace)
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return fieldLocation{}, fmt.Errorf("cannot resolve %q: input is not a struct", structNamespace)
	}

	rest := structNamespace
	if name := v.Type().Name(); name != "" {
		var ok bool
		if rest, ok = strings.CutPrefix(rest, name+"."); !ok {
			return fieldLocation{}, fmt.Errorf("cannot resolve %q against %s", structNamespace, name)
		}
	}

	containerName, rest := cutFieldName(rest)
	sf, ok := v.Type().FieldByName(containerName)
	if !ok || len(sf.Index) != 1 {
		return fieldLocation{}, fmt.Errorf("cannot resolve %q: field %q not found", structNamespace, containerName)
	}

	loc := fieldLocation{container: goReqName(sf)}
	tokens, field, ok := walkNamespace(v.Field(sf.Index[0]), rest, requestNamer(loc.container))
	if !ok {
		return fieldLocation{}, fmt.Errorf("cannot resolve %q against the request value", structNamespace)
	}
	if c := loc.container; c != HeaderTag && c != PathParamTag && c != QueryParamTag && c != BodyTag {
		// Not a request field, so use the Go name.
		tokens = append([]string{sf.Name}, tokens...)
		if field == "" {
			field = sf.Name
		}
	}
	if loc.container == QueryParamTag {
		tokens = names.resolve(tokens)
	}
	loc.tokens = tokens
	loc.field = field
	return loc, nil
}

// walkNamespace is used by locateField, e.g. ".Items[0].Name" becomes ["items", "0", "name"].
func walkNamespace(v reflect.Value, rest string, name func(reflect.StructField) (string, bool)) (tokens []string, field string, ok bool) {
	if rest == "" {
		return nil, "", true
	}
	for v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil, "", false
		}
		v = v.Elem()
	}

	switch {
	case rest[0] == '.' && v.Kind() == reflect.Struct:
		fieldName, remainder := cutFieldName(rest[1:])
		sf, found := v.Type().FieldByName(fieldName)
		if !found {
			return nil, "", false
		}
		fv, err := v.FieldByIndexErr(sf.Index)
		if err != nil {
			return nil, "", false
		}
		if tokens, field, ok = walkNamespace(fv, remainder, name); !ok {
			return nil, "", false
		}
		if token, emit := name(sf); emit {
			tokens = append([]string{token}, tokens...)
			if field == "" {
				field = token
			}
		}
		return tokens, field, true

	case rest[0] == '[' && (v.Kind() == reflect.Slice || v.Kind() == reflect.Array):
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			return nil, "", false
		}
		i, err := strconv.Atoi(rest[1:end])
		if err != nil || i < 0 || i >= v.Len() {
			return nil, "", false
		}
		if tokens, field, ok = walkNamespace(v.Index(i), rest[end+1:], name); !ok {
			return nil, "", false
		}
		return append([]string{rest[1:end]}, tokens...), field, true

	case rest[0] == '[' && v.Kind() == reflect.Map:
		// Map keys are printed unescaped and may contain "]", so try each "]" as the key's end.
		for end := len(rest) - 1; end > 0; end-- {
			if rest[end] != ']' {
				continue
			}
			key := rest[1:end]
			elem, found := mapValueByPrintedKey(v, key)
			if !found {
				continue
			}
			if tokens, field, ok = walkNamespace(elem, rest[end+1:], name); ok {
				return append([]string{key}, tokens...), field, true
			}
		}
		return nil, "", false
	}

	return nil, "", false
}

// mapValueByPrintedKey returns the value stored under the key whose %v form is printed.
func mapValueByPrintedKey(m reflect.Value, printed string) (reflect.Value, bool) {
	if m.Type().Key().Kind() == reflect.String {
		elem := m.MapIndex(reflect.ValueOf(printed).Convert(m.Type().Key()))
		return elem, elem.IsValid()
	}
	iter := m.MapRange()
	for iter.Next() {
		if fmt.Sprintf("%v", iter.Key()) == printed {
			return iter.Value(), true
		}
	}
	return reflect.Value{}, false
}

// cutFieldName splits the leading Go field name off s, e.g. "Name.First" → "Name", ".First".
func cutFieldName(s string) (string, string) {
	if i := strings.IndexAny(s, ".["); i >= 0 {
		return s[:i], s[i:]
	}
	return s, ""
}

// requestNamer returns the field naming function for a request part (body, query, header, path).
func requestNamer(container string) func(reflect.StructField) (string, bool) {
	switch container {
	case BodyTag:
		return jsonRequestName
	case QueryParamTag, PathParamTag:
		return paramRequestName
	default:
		return goReqRequestName
	}
}

// jsonRequestName names a body field the way encoding/json does.
func jsonRequestName(sf reflect.StructField) (string, bool) {
	name := tagName(sf, JSONTag)
	if name == "" && sf.Anonymous {
		t := sf.Type
		if t.Kind() == reflect.Ptr {
			t = t.Elem()
		}
		if t.Kind() == reflect.Struct {
			return "", false
		}
	}
	if name == "" || name == "-" {
		return sf.Name, true
	}
	return name, true
}

// paramRequestName names query and path fields by their goReq tag, falling back to the Go name
// with a lower-case first letter. For example:
//
//	CompanyID string `goReq:"id"` → "id"
//	CompanyID string             → "companyID"
func paramRequestName(sf reflect.StructField) (string, bool) {
	switch name := tagName(sf, GoReqTag); name {
	case "":
		return lowerFirst(sf.Name), true
	case "-":
		return sf.Name, true
	default:
		return name, true
	}
}

// goReqRequestName names header fields by their goReq tag, falling back to the Go name.
// For example:
//
//	UserID string `goReq:"X-User-Id"` → "X-User-Id"
//	UserID string `goReq:"-"`         → "UserID"
//	UserID string                      → "UserID"
func goReqRequestName(sf reflect.StructField) (string, bool) {
	if name := tagName(sf, GoReqTag); name != "" && name != "-" {
		return name, true
	}
	return sf.Name, true
}

// goReqName returns the name part of a field's goReq tag. For example:
//
//	Body struct{...} `goReq:"body,omitempty"` → "body"
//	Size int         `goReq:"size"`           → "size"
//	Size int                                  → ""
func goReqName(sf reflect.StructField) string {
	return tagName(sf, GoReqTag)
}

// tagName returns the part of the tag before the first comma.
func tagName(sf reflect.StructField, key string) string {
	name, _, _ := strings.Cut(sf.Tag.Get(key), ",")
	return name
}

func lowerFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToLower(r)) + s[size:]
}
