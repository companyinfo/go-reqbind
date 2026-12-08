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
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRuleDetail(t *testing.T) {
	stringType := reflect.TypeFor[string]()
	intType := reflect.TypeFor[int]()
	sliceType := reflect.TypeFor[[]string]()
	tests := []struct {
		name   string
		tag    string
		param  string
		kind   reflect.Kind
		typ    reflect.Type
		detail string
	}{
		{"required", "required", "", reflect.String, stringType, "S is required"},
		{"required variant", "required_if", "Kind a", reflect.String, stringType, "S is required"},
		{"format rule", "email", "", reflect.String, stringType, "S must be a valid email address"},
		{"oneof", "oneof", "a b", reflect.String, stringType, "S must be one of `a`, `b`"},
		{"oneof with quoted value", "oneof", "'a b' c", reflect.String, stringType, "S must be one of `a b`, `c`"},
		{"unique", "unique", "", reflect.Slice, sliceType, "S must not contain duplicates"},
		{"contains", "contains", "@", reflect.String, stringType, "S must contain `@`"},
		{"excludes", "excludes", "@", reflect.String, stringType, "S must not contain `@`"},
		{"startswith", "startswith", "NL", reflect.String, stringType, "S must start with `NL`"},
		{"endswith", "endswith", ".pdf", reflect.String, stringType, "S must end with `.pdf`"},
		{"datetime", "datetime", "2006-01-02", reflect.String, stringType, "S must be a date-time in the layout `2006-01-02`"},

		{"string len", "len", "6", reflect.String, stringType, "S must be exactly 6 characters long"},
		{"string min of one", "min", "1", reflect.String, stringType, "S must be at least 1 character long"},
		{"string gte", "gte", "3", reflect.String, stringType, "S must be at least 3 characters long"},
		{"string max", "max", "3", reflect.String, stringType, "S must be at most 3 characters long"},
		{"string gt", "gt", "3", reflect.String, stringType, "S must be longer than 3 characters"},
		{"string lt", "lt", "3", reflect.String, stringType, "S must be shorter than 3 characters"},
		{"string eq", "eq", "x", reflect.String, stringType, "S must be `x`"},
		{"string ne", "ne", "x", reflect.String, stringType, "S must not be `x`"},

		{"number eq", "eq", "5", reflect.Int, intType, "S must be 5"},
		{"number ne", "ne", "5", reflect.Int, intType, "S must not be 5"},
		{"number min", "min", "1", reflect.Int, intType, "S must be at least 1"},
		{"number max", "max", "100", reflect.Float64, reflect.TypeFor[float64](), "S must be at most 100"},
		{"number gt", "gt", "0", reflect.Uint, reflect.TypeFor[uint](), "S must be greater than 0"},
		{"number lt", "lt", "10", reflect.Int, intType, "S must be less than 10"},

		{"collection len", "len", "2", reflect.Slice, sliceType, "S must contain exactly 2 items"},
		{"collection ne", "ne", "2", reflect.Slice, sliceType, "S must not contain exactly 2 items"},
		{"collection min of one", "min", "1", reflect.Map, reflect.TypeFor[map[string]int](), "S must contain at least 1 item"},
		{"collection max", "max", "5", reflect.Slice, sliceType, "S must contain at most 5 items"},
		{"collection gt", "gt", "0", reflect.Slice, sliceType, "S must contain more than 0 items"},
		{"collection lt", "lt", "5", reflect.Slice, sliceType, "S must contain fewer than 5 items"},

		{"comparison on another kind", "min", "1", reflect.Struct, reflect.TypeFor[struct{}](), "S fails the `min` rule"},
		{"comparison without parameter", "gt", "", reflect.Int, intType, "S fails the `gt` rule"},
		{"comparison on time.Time", "gt", "1", reflect.Struct, reflect.TypeFor[time.Time](), "S fails the `gt` rule"},
		{"custom rule", "is-even", "", reflect.Int, intType, "S fails the `is-even` rule"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)

			ass.Equal(tt.detail, ruleDetail("S", tt.tag, tt.param, tt.kind, tt.typ))
		})
	}
}

func TestComposeDetailText(t *testing.T) {
	query := func(typ reflect.Type) fieldLocation {
		return fieldLocation{container: QueryParamTag, tokens: []string{"p"}, typ: typ}
	}
	body := func(typ reflect.Type, tokens ...string) fieldLocation {
		return fieldLocation{container: BodyTag, tokens: tokens, typ: typ}
	}
	tests := []struct {
		name   string
		loc    fieldLocation
		tag    string
		detail string
	}{
		{"boolean", query(reflect.TypeFor[bool]()), typeTag, "parameter `p` must be a boolean"},
		{"integer behind a pointer", query(reflect.TypeFor[*int8]()), typeTag, "parameter `p` must be an integer"},
		{"unsigned integer", query(reflect.TypeFor[uint16]()), typeTag, "parameter `p` must be a non-negative integer"},
		{"number", query(reflect.TypeFor[float32]()), typeTag, "parameter `p` must be a number"},
		{"time", query(reflect.TypeFor[time.Time]()), typeTag, "parameter `p` must be an RFC 3339 date-time"},
		{"query list", query(reflect.TypeFor[[]int]()), typeTag, "parameter `p` must be a list of integers"},
		{"own parsing", query(reflect.TypeFor[testTextValue]()), typeTag, "parameter `p` has an invalid value"},
		{"query list with own parsing", query(reflect.TypeFor[[]testTextValue]()), typeTag, "parameter `p` has an invalid value"},
		{"body string", body(reflect.TypeFor[string](), "name"), typeTag, "member `/name` must be a string"},
		{"body array", body(reflect.TypeFor[[]int](), "ids"), typeTag, "member `/ids` must be an array"},
		{"body object", body(reflect.TypeFor[map[string]int](), "m"), typeTag, "member `/m` must be an object"},
		{"body root", body(reflect.TypeFor[struct{}]()), typeTag, "the request body must be an object"},
		{"unknown type", body(nil, "x"), typeTag, "member `/x` has an invalid value"},
		{"path parameter", fieldLocation{container: PathParamTag, tokens: []string{"id"}, typ: reflect.TypeFor[int]()}, typeTag, "path parameter `id` must be an integer"},
		{"header", fieldLocation{container: HeaderTag, tokens: []string{"X-Count"}, typ: reflect.TypeFor[int]()}, typeTag, "header `X-Count` must be an integer"},
		{"unknown", query(nil), unknownTag, "parameter `p` is not supported"},
		{"malformed", query(nil), malformedTag, "parameter `p` is malformed"},
		{"malformed without a name", fieldLocation{container: QueryParamTag, tokens: []string{""}}, malformedTag, "the query string has a value without a parameter name"},
		{"empty", query(nil), emptyTag, "parameter `p` has no value"},
		{"other tag", query(nil), "other", "parameter `p` is invalid"},
		{"outside a request part", fieldLocation{tokens: []string{"Extra"}}, unknownTag, "field `Extra` is not supported"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)

			ass.Equal(tt.detail, composeDetailText(tt.loc, tt.tag))
		})
	}
}

// testTextValue parses itself, so a Detail cannot say what it accepts.
type testTextValue struct{}

func (*testTextValue) UnmarshalText([]byte) error { return nil }

func TestBind_QueryMapValueTypeDetail(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Counts map[string]int `goReq:"counts"`
		} `goReq:"query"`
	}

	ve, err := bindQuery(t, &request{}, "counts[a]=x", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("parameter `counts[a]` must be an integer", ve[0].Detail)
	}
}

func TestBind_BodyNestedTypeDetail(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			Items []struct {
				Qty int `json:"qty"`
			} `json:"items"`
		} `goReq:"body"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"items":"x"}`))

	ve, err := b.Bind(r, &request{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("member `/items` must be an array", ve[0].Detail)
	}
}

func TestBind_RuleDetailOnPointerFieldDescribesItsValue(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Name *string `goReq:"name" validate:"omitempty,min=3"`
		} `goReq:"query"`
	}

	ve, err := bindQuery(t, &request{}, "name=ab", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("parameter `name` must be at least 3 characters long", ve[0].Detail)
	}
}
