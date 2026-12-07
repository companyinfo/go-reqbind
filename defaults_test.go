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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// defaultsTestRequest has a default in every request part that allows one.
type defaultsTestRequest struct {
	Header struct {
		Language string `goReq:"Accept-Language" default:"nl"`
	} `goReq:"header"`
	Query struct {
		Limit  int      `goReq:"limit" default:"20" validate:"required,max=100"`
		Sort   []string `goReq:"sort" default:"-created,name"`
		Filter struct {
			Status string `goReq:"status" default:"active"`
		} `goReq:"filter"`
	} `goReq:"query"`
	Body struct {
		Locale string `json:"locale" default:"nl-NL"`
		Name   string `json:"name"`
	} `goReq:"body,omitempty"`
}

// bindDefaults binds a POST request with rawQuery and body using a binder built from cfg.
func bindDefaults(t *testing.T, cfg Config, target any, rawQuery, body string) ([]ValidationError, error) {
	t.Helper()
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return b.Bind(httptest.NewRequest(http.MethodPost, "/?"+rawQuery, strings.NewReader(body)), target, nil)
}

func TestBind_TagDefaultsFillAbsentValues(t *testing.T) {
	ass := assert.New(t)
	target := &defaultsTestRequest{}

	ve, err := bindDefaults(t, Config{}, target, "", `{"name":"x"}`)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("nl", target.Header.Language)
	ass.Equal(20, target.Query.Limit)
	ass.Equal([]string{"-created", "name"}, target.Query.Sort)
	ass.Equal("active", target.Query.Filter.Status)
	ass.Equal("nl-NL", target.Body.Locale)
	ass.Equal("x", target.Body.Name)
}

func TestBind_RequestValuesWinOverDefaults(t *testing.T) {
	ass := assert.New(t)
	b, err := New(Config{Defaults: []TypeDefaults{
		DefaultsFor(func(r *defaultsTestRequest) { r.Query.Limit = 50 }),
	}})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodPost, "/?limit=5&sort=id&filter[status]=closed", strings.NewReader(`{"locale":"en-GB"}`))
	r.Header.Set("Accept-Language", "en")
	target := &defaultsTestRequest{}

	ve, err := b.Bind(r, target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("en", target.Header.Language)
	ass.Equal(5, target.Query.Limit)
	ass.Equal([]string{"id"}, target.Query.Sort)
	ass.Equal("closed", target.Query.Filter.Status)
	ass.Equal("en-GB", target.Body.Locale)
}

func TestBind_ConfiguredDefaultsWinOverTagDefaults(t *testing.T) {
	ass := assert.New(t)
	cfg := Config{Defaults: []TypeDefaults{
		DefaultsFor(func(r *defaultsTestRequest) {
			r.Query.Limit = 50
			r.Body.Locale = "de-DE"
		}),
	}}
	target := &defaultsTestRequest{}

	ve, err := bindDefaults(t, cfg, target, "", "")

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal(50, target.Query.Limit)
	ass.Equal("de-DE", target.Body.Locale)
	ass.Equal("nl", target.Header.Language)
}

func TestBind_ConfiguredDefaultsBelongToTheirBinder(t *testing.T) {
	ass := assert.New(t)
	withDefaults := Config{Defaults: []TypeDefaults{
		DefaultsFor(func(r *defaultsTestRequest) { r.Query.Limit = 50 }),
	}}
	first, second := &defaultsTestRequest{}, &defaultsTestRequest{}

	_, err := bindDefaults(t, withDefaults, first, "", "")
	ass.NoError(err)
	_, err = bindDefaults(t, Config{}, second, "", "")
	ass.NoError(err)

	ass.Equal(50, first.Query.Limit)
	ass.Equal(20, second.Query.Limit)
}

func TestBind_ConfiguredDefaultsOnlyApplyToTheirType(t *testing.T) {
	ass := assert.New(t)
	type other struct {
		Query struct {
			Limit int `goReq:"limit"`
		} `goReq:"query"`
	}
	cfg := Config{Defaults: []TypeDefaults{
		DefaultsFor(func(r *defaultsTestRequest) { r.Query.Limit = 50 }),
	}}
	target := &other{}

	_, err := bindDefaults(t, cfg, target, "", "")

	ass.NoError(err)
	ass.Equal(0, target.Query.Limit)
}

func TestBind_DefaultsAreValidated(t *testing.T) {
	ass := assert.New(t)
	cfg := Config{Defaults: []TypeDefaults{
		DefaultsFor(func(r *defaultsTestRequest) { r.Query.Limit = 500 }),
	}}

	ve, err := bindDefaults(t, cfg, &defaultsTestRequest{}, "", "")

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("max", ve[0].Tag)
		ass.Equal("limit", ve[0].Source.Parameter)
	}
}

func TestBind_BlankQueryValueIsReportedEvenWithDefault(t *testing.T) {
	ass := assert.New(t)

	ve, err := bindDefaults(t, Config{}, &defaultsTestRequest{}, "limit=", "")

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(emptyTag, ve[0].Tag)
		ass.Equal("limit", ve[0].Source.Parameter)
	}
}

func TestBind_NilPointerBodyContainerGetsDefaults(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body *struct {
			Locale string `json:"locale" default:"nl-NL"`
			Name   string `json:"name"`
		} `goReq:"body"`
	}
	target := &request{}

	ve, err := bindDefaults(t, Config{}, target, "", `{"name":"x"}`)

	ass.NoError(err)
	ass.Empty(ve)
	if ass.NotNil(target.Body) {
		ass.Equal("nl-NL", target.Body.Locale)
		ass.Equal("x", target.Body.Name)
	}
}

func TestBind_SliceDefaultIsCopiedPerRequest(t *testing.T) {
	ass := assert.New(t)
	first, second := &defaultsTestRequest{}, &defaultsTestRequest{}

	_, err := bindDefaults(t, Config{}, first, "", "")
	ass.NoError(err)
	first.Query.Sort[0] = "changed"
	_, err = bindDefaults(t, Config{}, second, "", "")
	ass.NoError(err)

	ass.Equal([]string{"-created", "name"}, second.Query.Sort)
}

func TestBind_InvalidDefaultTagIsServerError(t *testing.T) {
	type badConversion struct {
		Query struct {
			Limit int `default:"abc"`
		} `goReq:"query"`
	}
	type pointerField struct {
		Query struct {
			Limit *int `default:"1"`
		} `goReq:"query"`
	}
	type pathField struct {
		Path struct {
			ID int `default:"1"`
		} `goReq:"path"`
	}
	type onContainer struct {
		Query struct {
			Limit int
		} `goReq:"query" default:"1"`
	}
	type outsideRequestPart struct {
		Extra struct {
			Limit int `default:"1"`
		}
	}
	type behindPointer struct {
		Query struct {
			Filter *struct {
				Status string `default:"active"`
			}
		} `goReq:"query"`
	}
	type inSliceElement struct {
		Body struct {
			Items []struct {
				Qty int `json:"qty" default:"1"`
			} `json:"items"`
		} `goReq:"body"`
	}
	type unexportedField struct {
		Query struct {
			limit int `default:"1"`
		} `goReq:"query"`
	}
	type mapField struct {
		Query struct {
			Meta map[string]string `default:"a"`
		} `goReq:"query"`
	}
	tests := []struct {
		name    string
		target  any
		message string
	}{
		{"value does not convert", &badConversion{}, `badConversion.Query.Limit: default "abc"`},
		{"pointer field", &pointerField{}, "pointerField.Query.Limit: a pointer field cannot have a default"},
		{"path parameter", &pathField{}, "pathField.Path: path parameters cannot have defaults"},
		{"on the container", &onContainer{}, "onContainer.Query: a default tag belongs on a field inside"},
		{"outside a request part", &outsideRequestPart{}, "outsideRequestPart.Extra: a default tag belongs on a field inside"},
		{"behind a pointer", &behindPointer{}, "behindPointer.Query.Filter: defaults cannot sit behind a pointer"},
		{"in slice elements", &inSliceElement{}, "inSliceElement.Body.Items: defaults inside slice elements cannot be applied"},
		{"unexported field", &unexportedField{}, "unexportedField.Query.limit: an unexported field cannot have defaults"},
		{"map field", &mapField{}, "mapField.Query.Meta: default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)

			ve, err := bindDefaults(t, Config{}, tt.target, "", "")

			ass.Nil(ve)
			ass.ErrorContains(err, tt.message)
		})
	}
}

func TestBind_InvalidDefaultTagFailsOnEveryCall(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Limit int `default:"abc"`
		} `goReq:"query"`
	}

	_, first := bindDefaults(t, Config{}, &request{}, "", "")
	_, second := bindDefaults(t, Config{}, &request{}, "", "")

	ass.Error(first)
	ass.Equal(first, second)
}

func TestBind_DefaultsInEmbeddedUnexportedStruct(t *testing.T) {
	ass := assert.New(t)
	type paging struct {
		Limit int `goReq:"limit" default:"20"`
	}
	type request struct {
		Query struct {
			paging
		} `goReq:"query"`
	}
	target := &request{}

	_, err := bindDefaults(t, Config{}, target, "", "")

	ass.NoError(err)
	ass.Equal(20, target.Query.Limit)
}

func TestUnmarshal_AppliesTagDefaults(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Limit int `goReq:"limit" default:"20"`
		} `goReq:"query"`
	}
	target := &request{}

	err := Unmarshal(*httptest.NewRequest(http.MethodGet, "/", nil), target, "")

	ass.NoError(err)
	ass.Equal(20, target.Query.Limit)
}

func TestNew_DefaultsWithoutFunction(t *testing.T) {
	ass := assert.New(t)

	b, err := New(Config{Defaults: []TypeDefaults{DefaultsFor[defaultsTestRequest](nil)}})

	ass.Nil(b)
	ass.ErrorContains(err, "must be built with DefaultsFor and a non-nil function")
}
