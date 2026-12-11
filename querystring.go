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
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// malformedTag is the Tag of a query key that does not follow the bracket notation.
const malformedTag = "malformed"

// queryStringPattern matches bracket keys such as filter[entity_id][v2].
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

// emptyTag is the violation Tag for a query key the client sent without a value, e.g. "?page=".
const emptyTag = "empty"

var (
	// errUnknownQueryKey tells decodeQuery that a query key matches no field.
	errUnknownQueryKey = errors.New("reqbind: unknown query key")

	// errEmptyQueryValue tells decodeQuery that a key matching a field was sent without a value.
	errEmptyQueryValue = errors.New("reqbind: query key has no value")
)

// ParsedQueryString represents a parsed and categorized query string parameter.
type ParsedQueryString struct {
	Key       string
	InnerKeys []string
	Values    []string
}

// queryNames remembers query keys as the client sent them, so violations use those names, e.g.
// "Page" rather than "page".
type queryNames map[string][]string

// record stores the names the client sent for a bound key.
func (n queryNames) record(canonical, sent []string) {
	if n == nil {
		return
	}
	for i := 1; i <= len(canonical); i++ {
		n[queryNamesKey(canonical[:i])] = slices.Clone(sent[:i])
	}
}

// resolve swaps field names for the names the client sent, where known.
func (n queryNames) resolve(tokens []string) []string {
	for i := len(tokens); i > 0; i-- {
		if sent, ok := n[queryNamesKey(tokens[:i])]; ok {
			return append(slices.Clone(sent), tokens[i:]...)
		}
	}
	return tokens
}

func queryNamesKey(tokens []string) string {
	// NUL separates the tokens; it cannot appear in a Go field name.
	return strings.Join(tokens, "\x00")
}

// decodeQuery binds the query string of r into the goReq:"query" field and returns its
// violations. An invalid field means the target has none, so every key is unknown.
func decodeQuery(r *http.Request, field reflect.Value, s decodeSettings, names queryNames) ([]ValidationError, error) {
	// Requests built by hand may have no URL.
	if r.URL == nil {
		return nil, nil
	}
	query := r.URL.Query()
	var violations []ValidationError
	for _, key := range slices.Sorted(maps.Keys(query)) {
		pqs, err := parseQueryString(key, query[key])
		if err != nil {
			loc := fieldLocation{container: QueryParamTag, tokens: []string{key}}
			violations = append(violations, sourceViolation(loc, malformedTag, s.detailFunc))
			continue
		}

		var loc fieldLocation
		err = errUnknownQueryKey
		if field.IsValid() {
			loc, err = bindQueryKey(pqs, field, names)
		}
		switch {
		case err == nil:
		case errors.Is(err, errInvalidScalar):
			violations = append(violations, sourceViolation(loc, typeTag, s.detailFunc))
		case errors.Is(err, errEmptyQueryValue):
			violations = append(violations, sourceViolation(loc, emptyTag, s.detailFunc))
		case errors.Is(err, errUnknownQueryKey):
			if s.disallowUnknownQuery {
				sent := pqs.names()
				loc = fieldLocation{container: QueryParamTag, tokens: []string{key}, field: sent[len(sent)-1]}
				violations = append(violations, sourceViolation(loc, unknownTag, s.detailFunc))
			}
		default:
			return nil, err
		}
	}
	return violations, nil
}

// parseQueryString splits a key like "filter[a][b]" into "filter" and ["a", "b"].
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

	name, rest, _ := strings.Cut(key, "[")
	pqs.Key = name
	pqs.InnerKeys = strings.Split(strings.TrimSuffix(rest, "]"), "][")
	return pqs, nil
}

// names returns the key and its inner keys, as the client sent them.
func (p *ParsedQueryString) names() []string {
	return append([]string{p.Key}, p.InnerKeys...)
}

// queryPath is where a query key binds, as found by resolveQueryPath.
type queryPath struct {
	indexes   []int
	inMap     bool
	mapKey    string
	canonical []string
	field     string
}

// bindQueryKey stores the value of one query key in its field.
func bindQueryKey(pqs *ParsedQueryString, container reflect.Value, names queryNames) (fieldLocation, error) {
	sent := pqs.names()
	path, err := resolveQueryPath(container.Type(), sent)
	if err != nil {
		return fieldLocation{}, err
	}
	names.record(path.canonical, sent)
	loc := fieldLocation{container: QueryParamTag, tokens: sent, field: path.field}

	// "?page=" is a client mistake, e.g. an unset variable in a URL template, so it is reported
	// instead of falling back to the default or the zero value.
	if slices.Contains(pqs.Values, "") {
		return loc, errEmptyQueryValue
	}

	field := container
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
		loc.typ = field.Type().Elem()
		return loc, setMapValue(field, path.mapKey, strings.Join(pqs.Values, ","))
	}
	loc.typ = field.Type()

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

// resolveQueryPath finds the field a query key binds to, e.g. ["filter", "status"] →
// Filter.Status. It returns errUnknownQueryKey when there is none.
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
			token, _ := paramRequestName(sf)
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

// queryFieldByName finds a field by its goReq tag or Go name, e.g. "page" → Page.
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

// setMapValue stores raw under key in a map field, creating the map if needed.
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
