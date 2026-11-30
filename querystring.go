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

// queryStringPattern defines the regex pattern for matching bracket-notation query strings.
var queryStringPattern = regexp.MustCompile(`(?P<key>\w+)(?P<innerKeys>(\[[a-zA-Z]+])+)$`)

var (
	// ErrMalformedQueryString is returned when the query string has an invalid structure (e.g. mismatched brackets).
	ErrMalformedQueryString = errors.New("invalid query string")
	// ErrEmptyQueryParam is returned when an empty query parameter is encountered.
	ErrEmptyQueryParam = errors.New("empty query param")
)

// ParsedQueryString represents a parsed and categorized query string parameter.
type ParsedQueryString struct {
	Key       string
	InnerKeys []string
	Values    []string
}

// decodeQueryParams converts query string parameters into the given struct. It returns the
// location of every parameter whose value does not convert to its field's type. Keys are visited
// in sorted order so the failures come back in a stable order.
func decodeQueryParams(query url.Values, target reflect.Value) ([]fieldLocation, error) {
	var failures []fieldLocation
	for _, key := range slices.Sorted(maps.Keys(query)) {
		pqs, err := parseQueryString(key, query[key])
		if err != nil {
			return nil, err
		}
		loc, err := parsedQueryToStruct(pqs, target)
		if errors.Is(err, errInvalidScalar) {
			failures = append(failures, loc)
		} else if err != nil {
			return nil, err
		}
	}
	return failures, nil
}

// parseQueryString parses a query string key based on bracket notation.
func parseQueryString(key string, value any) (*ParsedQueryString, error) {
	pqs := &ParsedQueryString{}
	// Check if it is a nested query string with bracket notation.
	if strings.Contains(key, "[") || strings.Contains(key, "]") {
		if !queryStringPattern.MatchString(key) {
			return nil, ErrMalformedQueryString
		}

		// Extract the key and nested path.
		parsed := make(map[string]string)
		matched := queryStringPattern.FindStringSubmatch(key)
		for index, name := range queryStringPattern.SubexpNames() {
			if index != 0 {
				parsed[name] = matched[index]
			}
		}

		// Parse the inner keys from the bracket notation.
		innerKeys, err := extractInnerKeys(parsed["innerKeys"])
		if err != nil {
			return nil, err
		}

		pqs.Key = parsed["key"]
		pqs.InnerKeys = innerKeys
	} else {
		// Simple query string without bracket notation.
		pqs.Key = key
	}

	// Parse value.
	//lint:ignore S1034 switch case is much cleaner than if/else here.
	switch value.(type) {
	case string:
		pqs.Values = strings.Split(value.(string), ",")
	case []string:
		pqs.Values = value.([]string)
	}

	return pqs, nil
}

// extractInnerKeys parses the nested part of the query string and extracts the inner keys.
// For example, it parses [company][id] and returns [company, id] as the inner keys.
func extractInnerKeys(input string) ([]string, error) {
	if len(input) == 0 {
		return nil, ErrEmptyQueryParam
	}
	result := make([]string, 0)
	fieldName := ""

	// Iterate over characters and extract field names between brackets.
	for _, c := range input {
		if string(c) == "[" {
			continue
		}

		if string(c) == "]" {
			if len(fieldName) == 0 {
				return nil, ErrMalformedQueryString
			}
			result = append(result, fieldName)
			fieldName = ""
			continue
		}

		fieldName = fieldName + string(c)
	}

	return result, nil
}

// parsedQueryToStruct converts a parsed query string into the target struct fields. The returned
// location names the field that was bound, for reporting a conversion failure.
func parsedQueryToStruct(pqs *ParsedQueryString, target reflect.Value) (fieldLocation, error) {
	loc := fieldLocation{container: QueryParamTag}

	field, token, isField, err := findField(target, pqs.Key)
	if err != nil {
		return loc, err
	}
	loc.tokens = append(loc.tokens, token)
	if isField {
		loc.field = token
	}

	var mapKey string
	for _, p := range pqs.InnerKeys {
		mapKey = p
		if field, token, isField, err = findField(field, p); err != nil {
			return loc, err
		}
		loc.tokens = append(loc.tokens, token)
		if isField {
			loc.field = token
		}
	}

	if !field.IsValid() || !field.CanSet() {
		return loc, fmt.Errorf("cannot set value to the attribute %s", field.String())
	}

	joined := strings.Join(pqs.Values, ",")
	switch {
	case isTextUnmarshaler(field.Type()):
		err = setScalar(field, joined)
	case field.Kind() == reflect.Slice:
		err = setSlice(field, splitValues(pqs.Values[0]))
	case field.Kind() == reflect.Map:
		err = setMapValue(field, mapKey, joined)
	default:
		err = setScalar(field, joined)
	}
	return loc, err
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

// findField locates a struct field by its goReq tag or its Title-cased Go name, or returns
// fieldValues itself when it is a map, fieldName being a key in it. token is the name the field is
// reported under: the walker's wire name for a struct field, the key itself for a map, in which
// case isField is false.
func findField(fieldValues reflect.Value, fieldName string) (field reflect.Value, token string, isField bool, err error) {
	caser := cases.Title(language.English, cases.NoLower)

	switch fieldValues.Kind() {
	case reflect.Struct:
		for i := 0; i < fieldValues.NumField(); i++ {
			f := fieldValues.Type().Field(i)
			if f.Tag.Get(GoReqTag) == fieldName || f.Name == caser.String(fieldName) {
				name, _ := queryWireName(f)
				return fieldValues.Field(i), name, true, nil
			}
		}
	case reflect.Map:
		if fieldValues.Type().Key().Kind() != reflect.String {
			return reflect.Value{}, "", false, fmt.Errorf("map keys must be strings, found %s",
				fieldValues.Type().Key().Kind())
		}
		return fieldValues, fieldName, false, nil

	default:
		return reflect.Value{}, "", false, fmt.Errorf("unsupported type: %s", fieldValues.Kind())
	}

	return reflect.Value{}, "", false, fmt.Errorf("field %q not found", fieldName)
}
