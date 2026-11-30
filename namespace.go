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

// pointerEscaper escapes an RFC 6901 reference token. "~" must be replaced before "/", which the
// replacer guarantees by matching each input byte once.
var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

// fieldLocation is where a validated field lives in the request: the container it was bound from
// and the wire names leading to it, below that container.
type fieldLocation struct {
	container string
	tokens    []string
	// field is the wire name of the deepest struct field on the path. Slice indexes and map keys
	// are not fields, so an element failure is named after the collection holding it.
	field string
}

// pointer renders the location as an RFC 6901 JSON pointer relative to the body root.
func (l fieldLocation) pointer() string {
	var sb strings.Builder
	for _, t := range l.tokens {
		sb.WriteByte('/')
		sb.WriteString(pointerEscaper.Replace(t))
	}
	return sb.String()
}

// parameter renders the location in bracket notation, e.g. "filter[entityId]". Tokens are not
// escaped: this is the name as the client sends it.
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

// locateField resolves a validator struct namespace (Go names, e.g. "Req.Body.Items[a].Name")
// against the validated value. The value, not only the type, is walked because map keys are
// printed unescaped inside "[…]" and may themselves contain ".", "[" or "]"; only the keys that
// really exist in the map tell which "]" closes the key. A query location is renamed through names
// to the keys the client sent, so far as the client sent them; names may be nil.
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
	tokens, field, ok := walkNamespace(v.Field(sf.Index[0]), rest, wireNamer(loc.container))
	if !ok {
		return fieldLocation{}, fmt.Errorf("cannot resolve %q against the request value", structNamespace)
	}
	if c := loc.container; c != HeaderTag && c != PathParamTag && c != QueryParamTag && c != BodyTag {
		// Not bound from the request, so the Go name is the only name there is.
		tokens = append([]string{sf.Name}, tokens...)
		if field == "" {
			field = sf.Name
		}
	}
	if loc.container == QueryParamTag {
		tokens = names.resolve(sf.Name, tokens)
	}
	loc.tokens = tokens
	loc.field = field
	return loc, nil
}

// walkNamespace follows rest (".Field", "[index]" or "[key]" segments) from v and returns the
// wire name of each segment, plus the wire name of the deepest struct field among them. ok is
// false when rest does not describe a path that exists in v.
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
		// The validator prints keys with %v and no escaping, so try every "]" as the key's end,
		// longest first, and keep the first candidate that is a real key and whose remainder
		// resolves too.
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

// cutFieldName splits a Go field name off the front of s. Go identifiers never contain "." or
// "[", so the first of either ends the name.
func cutFieldName(s string) (string, string) {
	if i := strings.IndexAny(s, ".["); i >= 0 {
		return s[:i], s[i:]
	}
	return s, ""
}

// wireNamer returns how a struct field is named on the wire for the given container. The bool
// is false when the field contributes no segment of its own.
func wireNamer(container string) func(reflect.StructField) (string, bool) {
	switch container {
	case BodyTag:
		return jsonWireName
	case QueryParamTag:
		return queryWireName
	default:
		return goReqWireName
	}
}

// jsonWireName mirrors encoding/json naming, including the flattening of embedded structs.
func jsonWireName(sf reflect.StructField) (string, bool) {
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

// queryWireName is the canonical name of a query field: its goReq tag, else its Go name with the
// first letter lower-cased (the query decoder matches "page" to the Go field Page). A field the
// client sent is reported under the key as sent instead; see queryNames.
func queryWireName(sf reflect.StructField) (string, bool) {
	switch name := tagName(sf, GoReqTag); name {
	case "":
		return lowerFirst(sf.Name), true
	case "-":
		return sf.Name, true
	default:
		return name, true
	}
}

// goReqWireName names header and path fields by their goReq tag.
func goReqWireName(sf reflect.StructField) (string, bool) {
	if name := tagName(sf, GoReqTag); name != "" && name != "-" {
		return name, true
	}
	return sf.Name, true
}

// goReqName returns the name part of a field's goReq tag.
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
