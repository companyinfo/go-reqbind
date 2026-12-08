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
	"strings"
	"time"
)

// This file writes the default Detail of a violation: a sentence a client developer can act on,
// e.g. "parameter `page` must be at least 1". It never repeats the value the client sent, since
// that may be personal data. Config.DetailFunc can replace the text per violation.

// subject names where a violation sits, as the first words of its Detail. For example:
//
//	query  filter[status] → "parameter `filter[status]`"
//	path   id             → "path parameter `id`"
//	header X-Request-Id   → "header `X-Request-Id`"
//	body   /items/0/qty   → "member `/items/0/qty`", or "the request body" for the body itself
func (l fieldLocation) subject() string {
	switch l.container {
	case QueryParamTag:
		return "parameter `" + l.parameter() + "`"
	case PathParamTag:
		return "path parameter `" + l.parameter() + "`"
	case HeaderTag:
		return "header `" + l.parameter() + "`"
	case BodyTag:
		if len(l.tokens) == 0 {
			return "the request body"
		}
		return "member `" + l.pointer() + "`"
	default:
		return "field `" + l.parameter() + "`"
	}
}

// composeDetailText is the default Detail of a violation found while reading the request, before any
// validate rule runs: a value of the wrong type, or an unknown, malformed or empty query key.
func composeDetailText(loc fieldLocation, tag string) string {
	subject := loc.subject()
	switch tag {
	case typeTag:
		if expected := expectedValue(loc.typ, loc.container == BodyTag); expected != "" {
			return subject + " must be " + expected
		}
		return subject + " has an invalid value"
	case unknownTag:
		return subject + " is not supported"
	case malformedTag:
		// "?=x" sends a value without a name, e.g. from a URL built with an unset variable.
		if loc.container == QueryParamTag && loc.parameter() == "" {
			return "the query string has a value without a parameter name"
		}
		return subject + " is malformed"
	case emptyTag:
		return subject + " has no value"
	default:
		return subject + " is invalid"
	}
}

// kindNoun is how a value type is named in a Detail, e.g. "integer" in "must be an integer".
type kindNoun struct {
	singular string
	plural   string
}

var (
	booleanNoun  = kindNoun{"a boolean", "booleans"}
	integerNoun  = kindNoun{"an integer", "integers"}
	unsignedNoun = kindNoun{"a non-negative integer", "non-negative integers"}
	numberNoun   = kindNoun{"a number", "numbers"}
	stringNoun   = kindNoun{"a string", "strings"}
	dateTimeNoun = kindNoun{"an RFC 3339 date-time", "RFC 3339 date-times"}
)

var timeType = reflect.TypeFor[time.Time]()

// expectedValue describes the value a field of type t accepts, for a type violation. A query
// parameter that binds a []int accepts "a list of integers"; a body member of that type accepts
// "an array". It returns "" for types with their own parsing, such as uuid.UUID, whose rules it
// cannot describe.
func expectedValue(t reflect.Type, inBody bool) string {
	if t == nil {
		return ""
	}
	t = derefType(t)
	if noun, ok := scalarNoun(t); ok {
		return noun.singular
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		if inBody {
			return "an array"
		}
		if noun, ok := scalarNoun(derefType(t.Elem())); ok {
			return "a list of " + noun.plural
		}
	case reflect.Map, reflect.Struct:
		if inBody && !isTextUnmarshaler(t) {
			return "an object"
		}
	}
	return ""
}

// scalarNoun names a single value of type t, if it is one this package can describe.
func scalarNoun(t reflect.Type) (kindNoun, bool) {
	if t == timeType {
		return dateTimeNoun, true
	}
	if isTextUnmarshaler(t) {
		return kindNoun{}, false
	}
	switch t.Kind() {
	case reflect.Bool:
		return booleanNoun, true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return integerNoun, true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return unsignedNoun, true
	case reflect.Float32, reflect.Float64:
		return numberNoun, true
	case reflect.String:
		return stringNoun, true
	}
	return kindNoun{}, false
}

// formatRules are the validate rules that check a value's format, with the words that follow
// "must" in their Detail, e.g. "must be a valid email address".
var formatRules = map[string]string{
	"email":            "be a valid email address",
	"url":              "be a valid URL",
	"http_url":         "be a valid HTTP URL",
	"uri":              "be a valid URI",
	"uuid":             "be a valid UUID",
	"uuid3":            "be a valid version 3 UUID",
	"uuid4":            "be a valid version 4 UUID",
	"uuid5":            "be a valid version 5 UUID",
	"ip":               "be a valid IP address",
	"ipv4":             "be a valid IPv4 address",
	"ipv6":             "be a valid IPv6 address",
	"numeric":          "be numeric",
	"number":           "be a number",
	"alpha":            "contain only letters",
	"alphanum":         "contain only letters and digits",
	"boolean":          "be a boolean",
	"lowercase":        "be lower case",
	"uppercase":        "be upper case",
	"hexadecimal":      "be hexadecimal",
	"base64":           "be valid base64",
	"json":             "be valid JSON",
	"jwt":              "be a valid JWT",
	"e164":             "be a phone number in E.164 format",
	"iso3166_1_alpha2": "be an ISO 3166-1 alpha-2 country code",
	"iso3166_1_alpha3": "be an ISO 3166-1 alpha-3 country code",
	"iso4217":          "be an ISO 4217 currency code",
	"bic":              "be a valid BIC",
	"semver":           "be a semantic version",
}

// ruleDetail is the default Detail of a failed validate rule. It knows the common built-in rules;
// any other rule, such as a custom one, gets "… fails the `rule` rule". For example:
//
//	required          → "parameter `filter[status]` is required"
//	oneof=a b         → "parameter `sort` must be one of `a`, `b`"
//	min=3 on a string → "member `/name` must be at least 3 characters long"
//	min=1 on a slice  → "member `/items` must contain at least 1 item"
//	email             → "member `/contact` must be a valid email address"
func ruleDetail(subject, tag, param string, kind reflect.Kind, t reflect.Type) string {
	if strings.HasPrefix(tag, "required") {
		return subject + " is required"
	}
	if format, ok := formatRules[tag]; ok {
		return subject + " must " + format
	}

	switch tag {
	case "oneof":
		return subject + " must be one of " + quoteList(splitOneOf(param))
	case "unique":
		return subject + " must not contain duplicates"
	case "contains":
		return subject + " must contain `" + param + "`"
	case "excludes":
		return subject + " must not contain `" + param + "`"
	case "startswith":
		return subject + " must start with `" + param + "`"
	case "endswith":
		return subject + " must end with `" + param + "`"
	case "datetime":
		return subject + " must be a date-time in the layout `" + param + "`"
	}

	// Comparisons need a parameter; without one, e.g. gt on a time.Time, they compare with now.
	if param != "" && (t == nil || derefType(t) != timeType) {
		if detail, ok := comparisonDetail(tag, param, kind); ok {
			return subject + " " + detail
		}
	}
	return subject + " fails the `" + tag + "` rule"
}

// comparisonDetail finishes the Detail of a len, min, max, eq, ne, gt, gte, lt or lte rule. What
// is compared depends on the field: a string's length, a number's value, or a collection's size.
func comparisonDetail(tag, param string, kind reflect.Kind) (string, bool) {
	switch kind {
	case reflect.String:
		chars := plural(param, "character", "characters")
		switch tag {
		case "len":
			return fmt.Sprintf("must be exactly %s %s long", param, chars), true
		case "min", "gte":
			return fmt.Sprintf("must be at least %s %s long", param, chars), true
		case "max", "lte":
			return fmt.Sprintf("must be at most %s %s long", param, chars), true
		case "gt":
			return fmt.Sprintf("must be longer than %s %s", param, chars), true
		case "lt":
			return fmt.Sprintf("must be shorter than %s %s", param, chars), true
		case "eq":
			return "must be `" + param + "`", true
		case "ne":
			return "must not be `" + param + "`", true
		}

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		switch tag {
		case "len", "eq":
			return "must be " + param, true
		case "ne":
			return "must not be " + param, true
		case "min", "gte":
			return "must be at least " + param, true
		case "max", "lte":
			return "must be at most " + param, true
		case "gt":
			return "must be greater than " + param, true
		case "lt":
			return "must be less than " + param, true
		}

	case reflect.Slice, reflect.Array, reflect.Map:
		items := plural(param, "item", "items")
		switch tag {
		case "len", "eq":
			return fmt.Sprintf("must contain exactly %s %s", param, items), true
		case "ne":
			return fmt.Sprintf("must not contain exactly %s %s", param, items), true
		case "min", "gte":
			return fmt.Sprintf("must contain at least %s %s", param, items), true
		case "max", "lte":
			return fmt.Sprintf("must contain at most %s %s", param, items), true
		case "gt":
			return fmt.Sprintf("must contain more than %s %s", param, items), true
		case "lt":
			return fmt.Sprintf("must contain fewer than %s %s", param, items), true
		}
	}
	return "", false
}

// plural picks the word that goes with count, e.g. "1 item" but "2 items".
func plural(count, one, many string) string {
	if count == "1" {
		return one
	}
	return many
}

// splitOneOf reads the values of a oneof rule like the validator does: separated by spaces, and
// quoted with ' when a value has a space. For example, "a 'b c'" gives "a" and "b c".
func splitOneOf(param string) []string {
	var values []string
	for param = strings.TrimSpace(param); param != ""; param = strings.TrimSpace(param) {
		end := strings.IndexByte(param, ' ')
		if param[0] == '\'' {
			if closing := strings.IndexByte(param[1:], '\''); closing >= 0 {
				values = append(values, param[1:closing+1])
				param = param[closing+2:]
				continue
			}
		}
		if end < 0 {
			end = len(param)
		}
		values = append(values, param[:end])
		param = param[end:]
	}
	return values
}

// quoteList writes the values of a oneof rule as "`a`, `b`".
func quoteList(values []string) string {
	for i, v := range values {
		values[i] = "`" + v + "`"
	}
	return strings.Join(values, ", ")
}
