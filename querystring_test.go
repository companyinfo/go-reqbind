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
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
)

// queryTestRequest has one query field of every shape the key resolver tells apart.
type queryTestRequest struct {
	Query struct {
		Page struct {
			Number int `validate:"min=1"`
		}
		Filter struct {
			EntityID string `goReq:"entityId"`
			User     struct{ Name string }
			Meta     map[string]string `goReq:"meta"`
			People   map[string]struct{ Name string }
			Secret   string `goReq:"-"`
		}
	} `goReq:"query"`
}

// bindQuery binds a GET request carrying rawQuery with a fresh binder.
func bindQuery(t *testing.T, target any, rawQuery string, opts *BindOptions) ([]ValidationError, error) {
	t.Helper()
	b, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	return b.Bind(httptest.NewRequest(http.MethodGet, "/?"+rawQuery, nil), target, opts)
}

func TestBind_QueryKeysAcceptDigitsUnderscoreAndHyphen(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Filter struct {
				EntityUnderscore string `goReq:"entity_id"`
				V2               string `goReq:"v2"`
				EntityHyphen     string `goReq:"entity-id"`
			} `goReq:"filter"`
			SortBy2 struct {
				Field string `goReq:"field"`
			} `goReq:"sort_by-2"`
		} `goReq:"query"`
	}
	target := &request{}

	ve, err := bindQuery(t, target, "filter[entity_id]=a&filter[v2]=b&filter[entity-id]=c&sort_by-2[field]=d", nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("a", target.Query.Filter.EntityUnderscore)
	ass.Equal("b", target.Query.Filter.V2)
	ass.Equal("c", target.Query.Filter.EntityHyphen)
	ass.Equal("d", target.Query.SortBy2.Field)
}

// familyTestRequest groups query parameters in families: filter[family][name], filter[family][age].
type familyTestRequest struct {
	Query struct {
		Filter struct {
			Family struct {
				Name string
				Age  int `goReq:"age" validate:"lte=120"`
			}
		} `goReq:"filter"`
	} `goReq:"query"`
}

func TestBind_QueryFamilyBindsNestedKeys(t *testing.T) {
	ass := assert.New(t)
	target := &familyTestRequest{}

	ve, err := bindQuery(t, target, "filter[family][name]=24&filter[family][age]=30", nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("24", target.Query.Filter.Family.Name)
	ass.Equal(30, target.Query.Filter.Family.Age)
}

func TestBind_QueryFamilyRuleFailureNamesFullKey(t *testing.T) {
	ass := assert.New(t)

	ve, err := bindQuery(t, &familyTestRequest{}, "filter[family][age]=200", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("lte", ve[0].Tag)
		ass.Equal("120", ve[0].Param)
		ass.Equal("filter[family][age]", ve[0].Source.Parameter)
		ass.Equal("age", ve[0].Field)
	}
}

// unknownQueryKeys are keys that resolve to nothing bindable in queryTestRequest.
var unknownQueryKeys = []struct {
	name  string
	key   string
	field string
}{
	{name: "no such top-level field", key: "_", field: "_"},
	{name: "no such struct member", key: "filter[nope]", field: "nope"},
	{name: "inner key on a scalar", key: "page[number][x]", field: "x"},
	{name: "key addresses a struct", key: "filter[user]", field: "user"},
	{name: "map without a key", key: "filter[meta]", field: "meta"},
	{name: "extra key after a map key", key: "filter[meta][a][b]", field: "b"},
	{name: "map of structs element", key: "filter[people][a]", field: "a"},
	{name: "extra key on a map of structs", key: "filter[people][a][name]", field: "name"},
	{name: "skipped field by tag", key: "filter[-]", field: "-"},
	{name: "skipped field by Go name", key: "filter[secret]", field: "secret"},
}

func TestBind_UnknownQueryKeyIgnoredByDefault(t *testing.T) {
	for _, tt := range unknownQueryKeys {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)
			target := &queryTestRequest{}

			ve, err := bindQuery(t, target, url.Values{tt.key: {"x"}}.Encode()+"&page[number]=2", nil)

			ass.NoError(err)
			ass.Empty(ve)
			ass.Equal(2, target.Query.Page.Number)
			ass.Empty(target.Query.Filter.Secret)
		})
	}
}

func TestBind_UnknownQueryKeyReportedWhenDisallowed(t *testing.T) {
	for _, tt := range unknownQueryKeys {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)

			ve, err := bindQuery(t, &queryTestRequest{}, url.Values{tt.key: {"x"}}.Encode()+"&page[number]=2",
				&BindOptions{DisallowUnknownQuery: true})

			ass.NoError(err)
			if ass.Len(ve, 1) {
				ass.Equal(unknownTag, ve[0].Tag)
				ass.Equal(tt.key, ve[0].Source.Parameter)
				ass.Equal(tt.field, ve[0].Field)
				ass.Empty(ve[0].Source.Pointer)
			}
		})
	}
}

func TestBind_MalformedQueryKeyReported(t *testing.T) {
	tests := []struct {
		name   string
		key    string
		detail string
	}{
		{name: "empty brackets", key: "filter[]", detail: "parameter `filter[]` is malformed"},
		{name: "unclosed bracket", key: "filter[a", detail: "parameter `filter[a` is malformed"},
		{name: "reversed brackets", key: "filter]a[", detail: "parameter `filter]a[` is malformed"},
		{name: "nested brackets", key: "filter[[a]]", detail: "parameter `filter[[a]]` is malformed"},
		{name: "no name before brackets", key: "[a]", detail: "parameter `[a]` is malformed"},
		{name: "text after brackets", key: "filter[a]b", detail: "parameter `filter[a]b` is malformed"},
		{name: "character outside the key alphabet", key: "filter[a.b]", detail: "parameter `filter[a.b]` is malformed"},
		{name: "empty key", key: "", detail: "the query string has a value without a parameter name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)

			ve, err := bindQuery(t, &queryTestRequest{}, url.Values{tt.key: {"x"}}.Encode(), nil)

			ass.NoError(err)
			if ass.Len(ve, 1) {
				ass.Equal(malformedTag, ve[0].Tag)
				ass.Equal(tt.key, ve[0].Source.Parameter)
				ass.Empty(ve[0].Field)
				ass.Equal(tt.detail, ve[0].Detail)
			}
		})
	}
}

func TestBind_QueryKeyReportedAsSent(t *testing.T) {
	tests := []struct {
		name  string
		query string
		param string
		tag   string
	}{
		{name: "type error, Title-cased", query: "Page[Number]=x", param: "Page[Number]", tag: typeTag},
		{name: "type error, lower-cased", query: "page[number]=x", param: "page[number]", tag: typeTag},
		{name: "rule failure, Title-cased", query: "Page[Number]=0", param: "Page[Number]", tag: "min"},
		{name: "rule failure, lower-cased", query: "page[number]=0", param: "page[number]", tag: "min"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)

			ve, err := bindQuery(t, &queryTestRequest{}, tt.query, nil)

			ass.NoError(err)
			if ass.Len(ve, 1) {
				ass.Equal(tt.tag, ve[0].Tag)
				ass.Equal(tt.param, ve[0].Source.Parameter)
				ass.Equal("number", ve[0].Field)
			}
		})
	}
}

func TestBind_QueryTypeErrorNamesAsSent(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Page struct {
				Number int `goReq:"number"`
			} `goReq:"page"`
			Filter struct {
				EntityID scalarTestColor `goReq:"entityId"`
			} `goReq:"filter"`
		} `goReq:"query"`
	}

	ve, err := bindQuery(t, &request{}, "page[number]=x&filter[entityId]=green", nil)

	ass.NoError(err)
	if ass.Len(ve, 2) {
		ass.Equal("filter[entityId]", ve[0].Source.Parameter)
		ass.Equal("page[number]", ve[1].Source.Parameter)
	}
}

func TestBind_QueryRuleFailureOnUnsentFieldUsesCanonicalName(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			ID string `validate:"required"`
		} `goReq:"query"`
	}

	ve, err := bindQuery(t, &request{}, "", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("iD", ve[0].Source.Parameter)
	}
}

func TestBind_QueryRuleFailureKeepsSentPrefixForUnsentField(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Filter struct {
				User struct {
					Name string
					Age  int `validate:"required"`
				}
			}
		} `goReq:"query"`
	}

	ve, err := bindQuery(t, &request{}, "Filter[User][Name]=x", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("Filter[User][age]", ve[0].Source.Parameter)
	}
}

func TestBind_QueryLastKeySentForAFieldNamesIt(t *testing.T) {
	ass := assert.New(t)

	// Keys are bound in sorted order, so "page[number]" is bound after "Page[Number]" and wins.
	ve, err := bindQuery(t, &queryTestRequest{}, "page[number]=0&Page[Number]=5", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("page[number]", ve[0].Source.Parameter)
	}
}

func TestBind_QueryPointerToStructAllocatedOnlyWhenBound(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Filter *struct {
				Name string `goReq:"name"`
			} `goReq:"filter"`
			Sort *struct {
				Field string `goReq:"field"`
			} `goReq:"sort"`
		} `goReq:"query"`
	}
	target := &request{}

	ve, err := bindQuery(t, target, "filter[name]=x&sort[nope]=y", nil)

	ass.NoError(err)
	ass.Empty(ve)
	if ass.NotNil(target.Query.Filter) {
		ass.Equal("x", target.Query.Filter.Name)
	}
	ass.Nil(target.Query.Sort)
}

func TestBind_QueryMapContainerBindsEveryKey(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query map[string]string `goReq:"query"`
	}
	target := &request{}

	ve, err := bindQuery(t, target, "a=1&b=2", nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal(map[string]string{"a": "1", "b": "2"}, target.Query)
}

func TestBind_QueryMapWithNonStringKeyIsServerError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Filter map[int]string `goReq:"filter"`
		} `goReq:"query"`
	}

	ve, err := bindQuery(t, &request{}, "filter[1]=x", nil)

	ass.Error(err)
	ass.Nil(ve)
}

func TestBind_MoreThanOneQueryFieldFails(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Paging struct {
			Page int `goReq:"page"`
		} `goReq:"query"`
		Filtering struct {
			Status string `goReq:"status"`
		} `goReq:"query"`
	}

	ve, err := bindQuery(t, &request{}, "page=2", nil)

	ass.ErrorContains(err, `at most one goReq:"query" field`)
	ass.Nil(ve)
}

func TestBind_QueryWithoutContainerReportedOnlyWhenUnknownDisallowed(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Header struct {
			Token string `goReq:"X-Token"`
		} `goReq:"header"`
	}

	ignored, errIgnored := bindQuery(t, &request{}, "a=1&b[]=2", nil)
	reported, errReported := bindQuery(t, &request{}, "a=1&b[]=2", &BindOptions{DisallowUnknownQuery: true})

	ass.NoError(errIgnored)
	ass.Empty(ignored)
	ass.NoError(errReported)
	if ass.Len(reported, 2) {
		ass.Equal(unknownTag, reported[0].Tag)
		ass.Equal("a", reported[0].Source.Parameter)
		ass.Equal(malformedTag, reported[1].Tag)
		ass.Equal("b[]", reported[1].Source.Parameter)
	}
}

func TestUnmarshalAndValidate_UnknownQueryKeyIsIgnored(t *testing.T) {
	ass := assert.New(t)
	target := &queryTestRequest{}
	r := httptest.NewRequest(http.MethodGet, "/?page[number]=2&_=123", nil)

	ve, err := UnmarshalAndValidate(*r, target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal(2, target.Query.Page.Number)
}

func TestBind_QueryRepeatedKeyOnSliceBindsAllValues(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			IDs []int `goReq:"ids"`
		} `goReq:"query"`
	}
	target := &request{}

	ve, err := bindQuery(t, target, "ids=1&ids=2", nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal([]int{1, 2}, target.Query.IDs)
}

func TestBind_QueryRepeatedKeyOnSliceSplitsEachValue(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Filter struct {
				IDs []int `goReq:"ids"`
			} `goReq:"filter"`
		} `goReq:"query"`
	}
	target := &request{}

	ve, err := bindQuery(t, target, "filter[ids]=1,2&filter[ids]=3", nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal([]int{1, 2, 3}, target.Query.Filter.IDs)
}

func TestBind_QueryRepeatedKeyOnSliceReportsTypeErrorInLaterValue(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			IDs []int `goReq:"ids"`
		} `goReq:"query"`
	}
	target := &request{}

	ve, err := bindQuery(t, target, "ids=1&ids=x", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(typeTag, ve[0].Tag)
		ass.Equal("ids", ve[0].Source.Parameter)
	}
	ass.Nil(target.Query.IDs)
}

func TestBind_QueryRepeatedKeyOnScalarJoinsValues(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Name string `goReq:"name"`
			Page int    `goReq:"page"`
		} `goReq:"query"`
	}
	target := &request{}

	ve, err := bindQuery(t, target, "name=a&name=b&page=1&page=2", nil)

	ass.NoError(err)
	ass.Equal("a,b", target.Query.Name)
	if ass.Len(ve, 1) {
		ass.Equal(typeTag, ve[0].Tag)
		ass.Equal("page", ve[0].Source.Parameter)
	}
}

func TestBind_QueryBlankValueReported(t *testing.T) {
	type request struct {
		Query struct {
			Page   int               `goReq:"page"`
			Name   string            `goReq:"name"`
			IDs    []int             `goReq:"ids"`
			Filter map[string]string `goReq:"filter"`
		} `goReq:"query"`
	}
	tests := []struct {
		name      string
		rawQuery  string
		parameter string
	}{
		{"int", "page=", "page"},
		{"key without equals sign", "page", "page"},
		{"string", "name=", "name"},
		{"slice", "ids=", "ids"},
		{"repeated key with one blank value", "ids=1&ids=", "ids"},
		{"map entry", "filter[status]=", "filter[status]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)

			ve, err := bindQuery(t, &request{}, tt.rawQuery, nil)

			ass.NoError(err)
			if ass.Len(ve, 1) {
				ass.Equal(emptyTag, ve[0].Tag)
				ass.Equal(tt.parameter, ve[0].Source.Parameter)
			}
		})
	}
}

func TestBind_QueryBlankValueOnUnknownKeyIgnored(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Page int `goReq:"page"`
		} `goReq:"query"`
	}

	ve, err := bindQuery(t, &request{}, "_=", nil)

	ass.NoError(err)
	ass.Empty(ve)
}
