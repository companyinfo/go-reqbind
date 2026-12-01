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
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// pathTestID is a uuid-like identifier decoded through encoding.TextUnmarshaler.
type pathTestID [16]byte

func (id *pathTestID) UnmarshalText(text []byte) error {
	s := string(text)
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return errors.New("invalid id")
	}
	b, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	if err != nil {
		return err
	}
	copy(id[:], b)
	return nil
}

type pathTestRequest struct {
	Path struct {
		ID   pathTestID `goReq:"id"`
		Slug string     `goReq:"slug"`
	} `goReq:"path"`
}

// ginParams mimics gin's ctx.Param: a name the route does not declare yields "".
func ginParams(params map[string]string) func(string) string {
	return func(name string) string {
		return params[name]
	}
}

func bindPath(t *testing.T, r *http.Request, target any, opts *BindOptions) ([]ValidationError, error) {
	t.Helper()
	b, err := New(Config{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return b.Bind(r, target, opts)
}

func TestBind_PathParamFuncBindsParameters(t *testing.T) {
	ass := assert.New(t)
	target := &pathTestRequest{}
	r := httptest.NewRequest(http.MethodGet, "/ignored", nil)

	ve, err := bindPath(t, r, target, &BindOptions{PathParam: ginParams(map[string]string{
		"id":   "6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91",
		"slug": "acme",
	})})

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal(byte(0x6f), target.Path.ID[0])
	ass.Equal("acme", target.Path.Slug)
}

func TestBind_PathParamTakesPrecedenceOverURLTemplate(t *testing.T) {
	ass := assert.New(t)
	target := &pathTestRequest{}
	r := httptest.NewRequest(http.MethodGet, "/other/route", nil)

	ve, err := bindPath(t, r, target, &BindOptions{
		URLTemplate: "/items/:id/:slug",
		PathParam: ginParams(map[string]string{
			"id":   "6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91",
			"slug": "from-func",
		}),
	})

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("from-func", target.Path.Slug)
}

func TestBind_PathParamWithoutURLBinds(t *testing.T) {
	ass := assert.New(t)
	target := &pathTestRequest{}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.URL = nil

	ve, err := bindPath(t, r, target, &BindOptions{PathParam: ginParams(map[string]string{
		"id":   "6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91",
		"slug": "acme",
	})})

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("acme", target.Path.Slug)
}

func TestBind_NoPathSourceWithPathContainerIsServerError(t *testing.T) {
	ass := assert.New(t)
	r := httptest.NewRequest(http.MethodGet, "/items/1/acme", nil)

	ve, err := bindPath(t, r, &pathTestRequest{}, &BindOptions{})

	ass.Error(err)
	ass.Nil(ve)
}

func TestBind_NoPathSourceWithoutPathContainerIsFine(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Page int `goReq:"page"`
		} `goReq:"query"`
	}
	target := &request{}
	r := httptest.NewRequest(http.MethodGet, "/items?page=2", nil)

	ve, err := bindPath(t, r, target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal(2, target.Query.Page)
}

func TestBind_PathParamMissingIsServerError(t *testing.T) {
	ass := assert.New(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	ve, err := bindPath(t, r, &pathTestRequest{}, &BindOptions{PathParam: ginParams(map[string]string{
		"id": "6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91",
	})})

	ass.ErrorContains(err, "slug")
	ass.Nil(ve)
}

func TestBind_URLTemplateMissingParameterIsServerError(t *testing.T) {
	ass := assert.New(t)
	r := httptest.NewRequest(http.MethodGet, "/items/6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91", nil)

	ve, err := bindPath(t, r, &pathTestRequest{}, &BindOptions{URLTemplate: "/items/:id"})

	ass.ErrorContains(err, "slug")
	ass.Nil(ve)
}

func TestBind_URLNotMatchingTemplateIsServerError(t *testing.T) {
	ass := assert.New(t)
	r := httptest.NewRequest(http.MethodGet, "/users/6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91/acme", nil)

	ve, err := bindPath(t, r, &pathTestRequest{}, &BindOptions{URLTemplate: "/items/:id/:slug"})

	ass.Error(err)
	ass.Nil(ve)
}

func TestBind_URLTemplateEmptySegmentIsServerError(t *testing.T) {
	ass := assert.New(t)
	r := httptest.NewRequest(http.MethodGet, "/items/6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91/", nil)

	ve, err := bindPath(t, r, &pathTestRequest{}, &BindOptions{URLTemplate: "/items/:id/:slug"})

	ass.ErrorContains(err, "slug")
	ass.Nil(ve)
}

func TestBind_PathParamInvalidTextUnmarshalerReportsTypeError(t *testing.T) {
	ass := assert.New(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	ve, err := bindPath(t, r, &pathTestRequest{}, &BindOptions{PathParam: ginParams(map[string]string{
		"id":   "not-a-uuid",
		"slug": "acme",
	})})

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(typeTag, ve[0].Tag)
		ass.Equal("id", ve[0].Source.Parameter)
		ass.Equal("id", ve[0].Field)
	}
}

func TestBind_UntaggedPathFieldBindsByLowerCasedGoName(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Path struct {
			CompanyID string
			Skipped   string `goReq:"-"`
		} `goReq:"path"`
	}
	target := &request{}
	r := httptest.NewRequest(http.MethodGet, "/ignored", nil)

	ve, err := bindPath(t, r, target, &BindOptions{PathParam: ginParams(map[string]string{
		"companyID": "123",
		"skipped":   "x",
		"Skipped":   "x",
	})})

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("123", target.Path.CompanyID)
	ass.Empty(target.Path.Skipped)
}

func TestBind_UntaggedPathFieldRuleFailureUsesRequestName(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Path struct {
			Year int `validate:"gte=2000"`
		} `goReq:"path"`
	}
	r := httptest.NewRequest(http.MethodGet, "/reports/1999", nil)

	ve, err := bindPath(t, r, &request{}, &BindOptions{URLTemplate: "/reports/:year"})

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("gte", ve[0].Tag)
		ass.Equal("year", ve[0].Source.Parameter)
		ass.Equal("year", ve[0].Field)
	}
}
