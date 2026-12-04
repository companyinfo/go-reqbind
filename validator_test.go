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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

type detailTestRequest struct {
	Header struct {
		UserID string `goReq:"X-User-Id" validate:"required"`
	} `goReq:"header"`
	Path struct {
		ID string `goReq:"id" validate:"uuid"`
	} `goReq:"path"`
	Query struct {
		Page struct {
			Number int `validate:"min=1"`
		}
		Status string `goReq:"status" validate:"omitempty,oneof=a b"`
	} `goReq:"query"`
	Body struct {
		User struct {
			Name string `json:"name" validate:"required"`
		} `json:"user"`
	} `goReq:"body"`
}

func bindDetailTestRequest(t *testing.T, cfg Config) []ValidationError {
	t.Helper()
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/items/nope?page[number]=0&status=c",
		strings.NewReader(`{"user":{}}`))
	ve, err := b.Bind(r, &detailTestRequest{}, &BindOptions{URLTemplate: "/items/:id"})
	if err != nil {
		t.Fatal(err)
	}
	return ve
}

func TestBind_DefaultDetailText(t *testing.T) {
	ass := assert.New(t)

	ve := bindDetailTestRequest(t, Config{})

	if ass.Len(ve, 5) {
		ass.Equal("Key: 'X-User-Id' Error:Field validation for 'X-User-Id' failed on the 'required' tag", ve[0].Detail)
		ass.Equal("Key: 'id' Error:Field validation for 'id' failed on the 'uuid' tag", ve[1].Detail)
		ass.Equal("Key: 'page[number]' Error:Field validation for 'Number' failed on the 'min' tag", ve[2].Detail)
		ass.Equal("Key: 'status' Error:Field validation for 'status' failed on the 'oneof' tag", ve[3].Detail)
		ass.Equal("Key: '/user/name' Error:Field validation for 'name' failed on the 'required' tag", ve[4].Detail)
	}
}

func TestBind_RuleAndRequestNameReported(t *testing.T) {
	ass := assert.New(t)

	ve := bindDetailTestRequest(t, Config{})

	if !ass.Len(ve, 5) {
		return
	}
	tests := []struct {
		name  string
		got   ValidationError
		tag   string
		param string
		field string
	}{
		{name: "header", got: ve[0], tag: "required", field: "X-User-Id"},
		{name: "path", got: ve[1], tag: "uuid", field: "id"},
		{name: "query untagged field", got: ve[2], tag: "min", param: "1", field: "number"},
		{name: "query oneof", got: ve[3], tag: "oneof", param: "a b", field: "status"},
		{name: "body", got: ve[4], tag: "required", field: "name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)
			ass.Equal(tt.tag, tt.got.Tag)
			ass.Equal(tt.param, tt.got.Param)
			ass.Equal(tt.field, tt.got.Field)
		})
	}
}

func TestBind_DetailFuncBuildsDetail(t *testing.T) {
	ass := assert.New(t)
	var received []ValidationError

	ve := bindDetailTestRequest(t, Config{DetailFunc: func(e ValidationError) string {
		received = append(received, e)
		return e.Field + " fails " + e.Tag
	}})

	if ass.Len(ve, 5) {
		ass.Equal("X-User-Id fails required", ve[0].Detail)
		ass.Equal("status fails oneof", ve[3].Detail)
		ass.Equal("name fails required", ve[4].Detail)
	}
	if ass.Len(received, 5) {
		ass.Equal("oneof", received[3].Tag)
		ass.Equal("a b", received[3].Param)
		ass.Equal("status", received[3].Field)
		ass.Equal("status", received[3].Source.Parameter)
		ass.Equal("/user/name", received[4].Source.Pointer)
	}
}

func TestBind_DetailFuncReceivesDefaultDetail(t *testing.T) {
	ass := assert.New(t)

	ve := bindDetailTestRequest(t, Config{DetailFunc: func(e ValidationError) string {
		if e.Tag == "oneof" {
			return "must be one of: " + e.Param
		}
		return e.Detail
	}})

	if ass.Len(ve, 5) {
		ass.Equal("Key: 'X-User-Id' Error:Field validation for 'X-User-Id' failed on the 'required' tag", ve[0].Detail)
		ass.Equal("must be one of: a b", ve[3].Detail)
	}
}

func TestBind_MapKeyAndValueFailuresHaveDistinctTags(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			Labels map[string]string `json:"labels" validate:"dive,keys,min=2,endkeys,required"`
		} `goReq:"body"`
	}

	ve, err := bindBody(t, &request{}, `{"labels":{"a":""}}`)

	ass.NoError(err)
	if ass.Len(ve, 2) {
		ass.Equal("min", ve[0].Tag)
		ass.Equal("2", ve[0].Param)
		ass.Equal("labels", ve[0].Field)
		ass.Equal("required", ve[1].Tag)
		ass.Empty(ve[1].Param)
		ass.Equal("labels", ve[1].Field)
	}
}

func TestBind_SliceElementFieldIsCollectionName(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			Tags []string `json:"tags" validate:"dive,min=2"`
		} `goReq:"body"`
	}

	ve, err := bindBody(t, &request{}, `{"tags":["ok","x"]}`)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/tags/1", ve[0].Source.Pointer)
		ass.Equal("tags", ve[0].Field)
	}
}

func TestBind_FieldOutsideContainerFieldIsGoName(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Extra string `validate:"required"`
	}

	ve, err := bindBody(t, &request{}, `{}`)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("Extra", ve[0].Field)
		ass.Equal("required", ve[0].Tag)
	}
}

func TestValidationError_JSONOmitsEmptyRuleFields(t *testing.T) {
	ass := assert.New(t)
	e := ValidationError{Detail: "bad"}
	e.Source.Pointer = "/name"

	out, err := json.Marshal(e)

	ass.NoError(err)
	ass.JSONEq(`{"detail":"bad","source":{"pointer":"/name"}}`, string(out))
}

func TestValidationError_JSONIncludesRuleFields(t *testing.T) {
	ass := assert.New(t)
	e := ValidationError{Detail: "bad", Tag: "oneof", Param: "a b", Field: "status"}
	e.Source.Parameter = "status"

	out, err := json.Marshal(e)

	ass.NoError(err)
	ass.JSONEq(`{"detail":"bad","source":{"parameter":"status"},"tag":"oneof","param":"a b","field":"status"}`, string(out))
}

func TestUnmarshalAndValidate_DefaultDetailAndRuleFields(t *testing.T) {
	ass := assert.New(t)
	r := httptest.NewRequest(http.MethodPost, "/items/nope?page[number]=0&status=c",
		strings.NewReader(`{"user":{}}`))

	ve, err := UnmarshalAndValidate(*r, &detailTestRequest{}, &Options{URLTemplate: "/items/:id"})

	ass.NoError(err)
	if ass.Len(ve, 5) {
		ass.Equal("Key: 'status' Error:Field validation for 'status' failed on the 'oneof' tag", ve[3].Detail)
		ass.Equal("oneof", ve[3].Tag)
		ass.Equal("a b", ve[3].Param)
		ass.Equal("status", ve[3].Field)
	}
}

func TestCustomValidatorValidate_DefaultDetailAndRuleFields(t *testing.T) {
	ass := assert.New(t)
	type input struct {
		Name string `json:"name" validate:"required"`
	}
	cv, err := NewCustomValidator(nil)
	if err != nil {
		t.Fatal(err)
	}

	ve, err := cv.Validate(&input{})

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("Key: 'Name' Error:Field validation for 'name' failed on the 'required' tag", ve[0].Detail)
		ass.Equal("required", ve[0].Tag)
		ass.Equal("Name", ve[0].Field)
	}
}
