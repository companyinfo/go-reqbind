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

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
)

type nsItem struct {
	Name string `json:"name" validate:"required"`
}

func bindBody(t *testing.T, target any, body string) ([]ValidationError, error) {
	t.Helper()
	b, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	return b.Bind(r, target, nil)
}

func bindURL(t *testing.T, target any, rawURL string, header http.Header) ([]ValidationError, error) {
	t.Helper()
	b, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, rawURL, nil)
	for k, vs := range header {
		for _, v := range vs {
			r.Header.Add(k, v)
		}
	}
	return b.Bind(r, target, nil)
}

func TestBind_BodyNestedContainerPointers(t *testing.T) {
	type request struct {
		Body struct {
			Items    map[string]nsItem            `json:"items" validate:"dive"`
			Ptrs     map[string]*nsItem           `json:"ptrs" validate:"dive"`
			List     []nsItem                     `json:"list" validate:"dive"`
			Grid     [][]nsItem                   `json:"grid" validate:"dive,dive"`
			Groups   map[string][]nsItem          `json:"groups" validate:"dive,dive"`
			Fixed    [2]nsItem                    `json:"fixed" validate:"omitempty,dive"`
			PtrSlice []*nsItem                    `json:"ptrSlice" validate:"dive"`
			Nested   map[string]map[string]nsItem `json:"nested" validate:"dive,dive"`
		} `goReq:"body"`
	}
	cases := []struct {
		name    string
		body    string
		pointer string
	}{
		{"map of structs", `{"items":{"a":{"name":""}}}`, "/items/a/name"},
		{"map of struct pointers", `{"ptrs":{"a":{"name":""}}}`, "/ptrs/a/name"},
		{"slice of structs", `{"list":[{"name":"x"},{"name":""}]}`, "/list/1/name"},
		{"slice of slices", `{"grid":[[],[{"name":"x"},{"name":""}]]}`, "/grid/1/1/name"},
		{"map of slices", `{"groups":{"a":[{"name":""}]}}`, "/groups/a/0/name"},
		{"array of structs", `{"fixed":[{"name":"x"},{"name":""}]}`, "/fixed/1/name"},
		{"slice of struct pointers", `{"ptrSlice":[{"name":""}]}`, "/ptrSlice/0/name"},
		{"map of maps", `{"nested":{"a":{"b":{"name":""}}}}`, "/nested/a/b/name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ass := assert.New(t)
			ve, err := bindBody(t, &request{}, tc.body)

			ass.NoError(err)
			if ass.Len(ve, 1) {
				ass.Equal(tc.pointer, ve[0].Source.Pointer)
				ass.Empty(ve[0].Source.Parameter)
				ass.Empty(ve[0].Source.Header)
			}
		})
	}
}

func TestBind_BodyMapKeysAreEscapedAndParsedWhole(t *testing.T) {
	type request struct {
		Body struct {
			M map[string]nsItem `json:"m" validate:"dive"`
		} `goReq:"body"`
	}
	cases := []struct {
		name    string
		key     string
		pointer string
	}{
		{"slash", "a/b", "/m/a~1b/name"},
		{"tilde", "~x", "/m/~0x/name"},
		{"tilde before slash", "~/", "/m/~0~1/name"},
		{"dot", "a.b", "/m/a.b/name"},
		{"closing bracket", "a]b", "/m/a]b/name"},
		{"bracket and dot", "a].Name", "/m/a].Name/name"},
		{"opening bracket", "a[0]", "/m/a[0]/name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ass := assert.New(t)
			body := `{"m":{` + quoteJSON(tc.key) + `:{"name":""}}}`

			ve, err := bindBody(t, &request{}, body)

			ass.NoError(err)
			if ass.Len(ve, 1) {
				ass.Equal(tc.pointer, ve[0].Source.Pointer)
			}
		})
	}
}

func TestBind_BodyAmbiguousMapKeysResolvedAgainstValue(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			M map[string]map[string]string `json:"m" validate:"dive,dive,min=2"`
		} `goReq:"body"`
	}

	ve, err := bindBody(t, &request{}, `{"m":{"a][b":{"c":"x"}}}`)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/m/a][b/c", ve[0].Source.Pointer)
	}
}

func TestBind_BodyMapKeyAndValueFailuresReportedSeparately(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			Labels map[string]string `json:"labels" validate:"dive,keys,min=2,endkeys,required"`
		} `goReq:"body"`
	}

	ve, err := bindBody(t, &request{}, `{"labels":{"a":""}}`)

	ass.NoError(err)
	if ass.Len(ve, 2) {
		ass.Equal("/labels/a", ve[0].Source.Pointer)
		ass.Equal("/labels/a", ve[1].Source.Pointer)
		ass.NotEqual(ve[0].Detail, ve[1].Detail)
	}
}

func TestBind_BodyEmbeddedStructIsFlattened(t *testing.T) {
	ass := assert.New(t)
	type Base struct {
		ID string `json:"id" validate:"required"`
	}
	type request struct {
		Body struct {
			Base
			Name string `json:"name"`
		} `goReq:"body"`
	}

	ve, err := bindBody(t, &request{}, `{"name":"x"}`)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/id", ve[0].Source.Pointer)
	}
}

func TestBind_BodyFieldWithoutJSONNameUsesGoName(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			Title string `json:",omitempty" validate:"required"`
		} `goReq:"body"`
	}

	ve, err := bindBody(t, &request{}, `{}`)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/Title", ve[0].Source.Pointer)
	}
}

func TestBind_BodyDetailUsesJSONFieldName(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			FirstName string `json:"firstName" validate:"required"`
		} `goReq:"body"`
	}

	ve, err := bindBody(t, &request{}, `{}`)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("Key: '/firstName' Error:Field validation for 'firstName' failed on the 'required' tag", ve[0].Detail)
	}
}

func TestBind_QueryNamesAsSent(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Page struct {
				Number int `validate:"min=1"`
			}
			Filter struct {
				EntityID string `goReq:"entityId" validate:"uuid"`
			}
		} `goReq:"query"`
	}

	ve, err := bindURL(t, &request{}, "/?page[number]=0&filter[entityId]=nope", nil)

	ass.NoError(err)
	if ass.Len(ve, 2) {
		ass.Equal("page[number]", ve[0].Source.Parameter)
		ass.Equal("filter[entityId]", ve[1].Source.Parameter)
		ass.Empty(ve[0].Source.Pointer)
		ass.Empty(ve[1].Source.Pointer)
	}
}

func TestBind_QueryMapValuesDive(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Filter struct {
				Meta map[string]string `goReq:"meta" validate:"dive,min=3"`
			}
		} `goReq:"query"`
	}

	ve, err := bindURL(t, &request{}, "/?filter[meta][ab]=x", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("filter[meta][ab]", ve[0].Source.Parameter)
		ass.Empty(ve[0].Source.Pointer)
	}
}

func TestBind_QueryFieldNamedLikeAnotherSourceSetsOnlyParameter(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			BodyType string `goReq:"bodyType" validate:"required"`
		} `goReq:"query"`
	}

	ve, err := bindURL(t, &request{}, "/", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("bodyType", ve[0].Source.Parameter)
		ass.Empty(ve[0].Source.Pointer)
		ass.Empty(ve[0].Source.Header)
	}
}

func TestBind_HeaderNamedLikeAnotherSourceSetsOnlyHeader(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Header struct {
			PathID string `goReq:"X-Path-Id" validate:"required"`
		} `goReq:"header"`
	}

	ve, err := bindURL(t, &request{}, "/", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("X-Path-Id", ve[0].Source.Header)
		ass.Empty(ve[0].Source.Parameter)
		ass.Empty(ve[0].Source.Pointer)
	}
}

func TestBind_ContainerFieldNameDoesNotDecideSource(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		BodyHeaders struct {
			Token string `goReq:"X-Token" validate:"required"`
		} `goReq:"header"`
	}

	ve, err := bindURL(t, &request{}, "/", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("X-Token", ve[0].Source.Header)
		ass.Empty(ve[0].Source.Pointer)
	}
}

func TestBind_BodyNonStringMapKeys(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			M map[int]nsItem `json:"m" validate:"dive"`
		} `goReq:"body"`
	}

	ve, err := bindBody(t, &request{}, `{"m":{"7":{"name":""}}}`)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/m/7/name", ve[0].Source.Pointer)
	}
}

func TestBind_QuerySkippedFieldUsesGoName(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Internal string `goReq:"-" validate:"required"`
		} `goReq:"query"`
	}

	ve, err := bindURL(t, &request{}, "/", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("Internal", ve[0].Source.Parameter)
	}
}

func TestBind_FieldOutsideContainerHasNoSource(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Extra string `validate:"required"`
	}

	ve, err := bindURL(t, &request{}, "/", nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Empty(ve[0].Source.Pointer)
		ass.Empty(ve[0].Source.Parameter)
		ass.Empty(ve[0].Source.Header)
		ass.Equal("Key: 'Extra' Error:Field validation for 'Extra' failed on the 'required' tag", ve[0].Detail)
	}
}

func TestBind_UnresolvableNamespaceIsServerError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			Name string `json:"name"`
		} `goReq:"body"`
	}
	b, err := New(Config{RegisterValidator: func(v *validator.Validate) error {
		v.RegisterStructValidation(func(sl validator.StructLevel) {
			sl.ReportError(sl.Current(), "missing", "Missing", "custom", "")
		}, request{})
		return nil
	}})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"x"}`))

	ve, err := b.Bind(r, &request{}, nil)

	ass.Nil(ve)
	ass.ErrorContains(err, "cannot resolve")
}

func quoteJSON(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}
