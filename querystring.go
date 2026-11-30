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
	"errors"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// malformedTag is the Tag of a query key that does not follow the bracket notation.
const malformedTag = "malformed"

// queryStringPattern matches a bracket-notation key such as filter[entity_id][v2]: a name and one
// or more non-empty bracketed inner keys, all made of letters, digits, "_" and "-".
var queryStringPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+(\[[A-Za-z0-9_-]+])+$`)

var (
	// ErrMalformedQueryString is returned when the query string has an invalid structure (e.g. mismatched brackets).
	//
	// Deprecated: Bind and the deprecated entry points report a malformed key as a ValidationError
	// with Tag "malformed"; this error is no longer returned.
	ErrMalformedQueryString = errors.New("invalid query string")
	// ErrEmptyQueryParam is returned when an empty query parameter is encountered.
	//
	// Deprecated: an empty bracket is reported as a ValidationError with Tag "malformed"; this
	// error is no longer returned.
	ErrEmptyQueryParam = errors.New("empty query param")
)

// errUnknownQueryKey marks a well-formed key that names nothing bindable in a query container.
var errUnknownQueryKey = errors.New("reqbind: unknown query key")

// ParsedQueryString represents a parsed and categorized query string parameter.
type ParsedQueryString struct {
	Key       string
	InnerKeys []string
	Values    []string
}

// queryNames maps the canonical tokens of each bound query key, and of each of its prefixes, to
// the tokens the client sent, so a rule failure can be reported under the name the client used.
// One is built per Bind call and is never shared.
type queryNames map[string][]string

// record notes that sent was bound to the field canonical names inside the named container. A
// later key for the same field replaces an earlier one, as its value does.
func (n queryNames) record(container string, canonical, sent []string) {
	if n == nil {
		return
	}
	for i := 1; i <= len(canonical); i++ {
		n[queryNamesKey(container, canonical[:i])] = slices.Clone(sent[:i])
	}
}

// resolve replaces the longest prefix of tokens the client sent with the names it used. Tokens
// beyond that prefix, e.g. a field the client did not send, keep their canonical name.
func (n queryNames) resolve(container string, tokens []string) []string {
	for i := len(tokens); i > 0; i-- {
		if sent, ok := n[queryNamesKey(container, tokens[:i])]; ok {
			return append(slices.Clone(sent), tokens[i:]...)
		}
	}
	return tokens
}

func queryNamesKey(container string, tokens []string) string {
	// NUL cannot appear in a Go field name and is unlikely in a key; it only has to keep tokens apart.
	return container + "\x00" + strings.Join(tokens, "\x00")
}

// queryContainer is a top-level field bound from the query string.
type queryContainer struct {
	name  string // the Go field name, which keys the queryNames
	value reflect.Value
}

// decodeQueryParams binds every query key into the first container that resolves it. Keys are
// visited in sorted order, so violations come back in a stable order. A malformed key is always
// a violation; a key no container resolves is one only when s.disallowUnknownQuery is set, and is
// ignored otherwise. With no containers every key is unknown.
func decodeQueryParams(query url.Values, containers []queryContainer, s decodeSettings, names queryNames) ([]ValidationError, error) {
	var violations []ValidationError
	for _, key := range slices.Sorted(maps.Keys(query)) {
		pqs, err := parseQueryString(key, query[key])
		if err != nil {
			loc := fieldLocation{container: QueryParamTag, tokens: []string{key}}
			violations = append(violations, sourceViolation(loc, malformedTag, s.detailFunc))
			continue
		}

		bound := false
		for _, c := range containers {
			loc, err := bindQueryKey(pqs, c, names)
			if errors.Is(err, errUnknownQueryKey) {
				continue
			}
			bound = true
			if errors.Is(err, errInvalidScalar) {
				violations = append(violations, sourceViolation(loc, typeTag, s.detailFunc))
			} else if err != nil {
				return nil, err
			}
			break
		}

		if !bound && s.disallowUnknownQuery {
			sent := pqs.names()
			loc := fieldLocation{container: QueryParamTag, tokens: []string{key}, field: sent[len(sent)-1]}
			violations = append(violations, sourceViolation(loc, unknownTag, s.detailFunc))
		}
	}
	return violations, nil
}

// parseQueryString splits a query key into its name and bracketed inner keys. A key that is empty,
// or that holds a bracket but does not follow queryStringPattern, gives ErrMalformedQueryString.
func parseQueryString(key string, values []string) (*ParsedQueryString, error) {
	if key == "" {
		return nil, ErrMalformedQueryString
	}
	pqs := &ParsedQueryString{Key: key, Values: values}
	if !strings.ContainsAny(key, "[]") {
		return pqs, nil
	}
	if !queryStringPattern.MatchString(key) {
		return nil, ErrMalformedQueryString
	}

	// The pattern guarantees the shape name[a][b]…[z], so this cannot produce empty keys.
	name, rest, _ := strings.Cut(key, "[")
	pqs.Key = name
	pqs.InnerKeys = strings.Split(strings.TrimSuffix(rest, "]"), "][")
	return pqs, nil
}

// names returns the key and its inner keys, as the client sent them.
func (p *ParsedQueryString) names() []string {
	return append([]string{p.Key}, p.InnerKeys...)
}

// queryPath is where a query key binds within a container: the struct field index at each level
// (pointers in between are followed) and, when it ends in a map, the key within that map.
type queryPath struct {
	indexes   []int
	inMap     bool
	mapKey    string
	canonical []string
	field     string
}

// bindQueryKey resolves pqs against the container and binds its value there. The returned location
// names the key as the client sent it, for reporting a conversion failure. A key that names
// nothing bindable gives errUnknownQueryKey and leaves the container untouched.
func bindQueryKey(pqs *ParsedQueryString, c queryContainer, names queryNames) (fieldLocation, error) {
	sent := pqs.names()
	path, err := resolveQueryPath(c.value.Type(), sent)
	if err != nil {
		return fieldLocation{}, err
	}
	names.record(c.name, path.canonical, sent)
	loc := fieldLocation{container: QueryParamTag, tokens: sent, field: path.field}

	field := c.value
	for _, i := range path.indexes {
		if field, err = allocPointers(field); err != nil {
			return loc, err
		}
		field = field.Field(i)
	}

	if path.inMap {
		if field, err = allocPointers(field); err != nil {
			return loc, err
		}
		return loc, setMapValue(field, path.mapKey, strings.Join(pqs.Values, ","))
	}

	if !field.CanSet() {
		return loc, fmt.Errorf("reqbind: cannot set the query field %s", strings.Join(path.canonical, "."))
	}
	if field.Kind() == reflect.Slice && !isTextUnmarshaler(field.Type()) {
		// Every repeated key adds its elements, so ?ids=1&ids=2 binds like ?ids=1,2.
		var raws []string
		for _, v := range pqs.Values {
			raws = append(raws, splitValues(v)...)
		}
		return loc, setSlice(field, raws)
	}
	return loc, setScalar(field, strings.Join(pqs.Values, ","))
}

// resolveQueryPath follows the names a client sent through t. Each name selects a struct field,
// except that the last one may be a key in a map. errUnknownQueryKey means the names lead nowhere
// a value can be stored: no such field, an inner key on a scalar, a map without exactly one key
// after it, or a path ending at a struct.
func resolveQueryPath(t reflect.Type, names []string) (queryPath, error) {
	var p queryPath
	for i, name := range names {
		t = derefType(t)
		switch {
		case t.Kind() == reflect.Struct && !isTextUnmarshaler(t):
			sf, ok := queryFieldByName(t, name)
			if !ok {
				return p, errUnknownQueryKey
			}
			token, _ := queryWireName(sf)
			p.indexes = append(p.indexes, sf.Index[0])
			p.canonical = append(p.canonical, token)
			p.field = token
			t = sf.Type

		case t.Kind() == reflect.Map && i == len(names)-1:
			if t.Key().Kind() != reflect.String {
				return p, fmt.Errorf("reqbind: query map keys must be strings, found %s", t.Key())
			}
			p.inMap = true
			p.mapKey = name
			p.canonical = append(p.canonical, name)
			t = t.Elem()

		default:
			return p, errUnknownQueryKey
		}
	}

	leaf := derefType(t)
	if leaf.Kind() == reflect.Struct && !isTextUnmarshaler(leaf) {
		return p, errUnknownQueryKey
	}
	if leaf.Kind() == reflect.Map && !p.inMap {
		return p, errUnknownQueryKey
	}
	return p, nil
}

// queryFieldByName finds the exported field of t whose goReq name is name, or whose Go name is
// name Title-cased. A field tagged goReq:"-" is never bound.
func queryFieldByName(t reflect.Type, name string) (reflect.StructField, bool) {
	title := cases.Title(language.English, cases.NoLower).String(name)
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		tag := tagName(sf, GoReqTag)
		if !sf.IsExported() || tag == "-" {
			continue
		}
		if tag == name || sf.Name == title {
			return sf, true
		}
	}
	return reflect.StructField{}, false
}

// allocPointers follows v through pointers, allocating each nil one.
func allocPointers(v reflect.Value) (reflect.Value, error) {
	for v.Kind() == reflect.Ptr {
		if v.IsNil() {
			if !v.CanSet() {
				return v, fmt.Errorf("reqbind: cannot allocate the query field of type %s", v.Type())
			}
			v.Set(reflect.New(v.Type().Elem()))
		}
		v = v.Elem()
	}
	return v, nil
}

// setMapValue stores raw under key in the map field, allocating the map when it is nil. An
// interface element, e.g. map[string]any, receives raw as a string.
func setMapValue(field reflect.Value, key, raw string) error {
	t := field.Type()
	elem := reflect.New(t.Elem()).Elem()
	if elem.Kind() == reflect.Interface {
		if !reflect.TypeOf(raw).AssignableTo(t.Elem()) {
			return fmt.Errorf("reqbind: cannot bind a value to a map element of type %s", t.Elem())
		}
		elem.Set(reflect.ValueOf(raw))
	} else if err := setScalar(elem, raw); err != nil {
		return err
	}
	if field.IsNil() {
		if !field.CanSet() {
			return fmt.Errorf("reqbind: cannot allocate the query map of type %s", t)
		}
		field.Set(reflect.MakeMap(t))
	}
	field.SetMapIndex(reflect.ValueOf(key).Convert(t.Key()), elem)
	return nil
}

// splitValues splits a comma-separated string into a slice of strings.
func splitValues(input string) []string {
	input = strings.TrimSpace(input)

	// Handle special cases where the input is empty or just a comma.
	if input == "" || input == "," {
		return nil
	}

	separatedValues := strings.Split(input, ",")

	return separatedValues
}
