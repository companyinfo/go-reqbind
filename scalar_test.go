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
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// scalarTestColor is a custom enum decoded through encoding.TextUnmarshaler.
type scalarTestColor int

func (c *scalarTestColor) UnmarshalText(text []byte) error {
	switch string(text) {
	case "red":
		*c = 1
	case "blue":
		*c = 2
	default:
		return errors.New("unknown color")
	}
	return nil
}

type scalarTestName string

type scalarTestTags []string

func TestSetScalar_ValidInput(t *testing.T) {
	when := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		ptr  any
		raw  string
		want any
	}{
		{"string", new(string), "abc", "abc"},
		{"named string", new(scalarTestName), "abc", scalarTestName("abc")},
		{"bool", new(bool), "true", true},
		{"int", new(int), "-42", -42},
		{"int8", new(int8), "-128", int8(-128)},
		{"int16", new(int16), "32767", int16(32767)},
		{"int32", new(int32), "-7", int32(-7)},
		{"int64", new(int64), "9223372036854775807", int64(9223372036854775807)},
		{"uint", new(uint), "42", uint(42)},
		{"uint8", new(uint8), "255", uint8(255)},
		{"uint16", new(uint16), "65535", uint16(65535)},
		{"uint32", new(uint32), "7", uint32(7)},
		{"uint64", new(uint64), "18446744073709551615", uint64(18446744073709551615)},
		{"float32", new(float32), "1.5", float32(1.5)},
		{"float64", new(float64), "-2.25", -2.25},
		{"text unmarshaler", new(scalarTestColor), "blue", scalarTestColor(2)},
		{"time", new(time.Time), "2026-11-30T12:00:00Z", when},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)

			err := setScalar(reflect.ValueOf(tt.ptr).Elem(), tt.raw)

			ass.NoError(err)
			ass.Equal(tt.want, reflect.ValueOf(tt.ptr).Elem().Interface())
		})
	}
}

func TestSetScalar_InvalidInput(t *testing.T) {
	tests := []struct {
		name string
		ptr  any
		raw  string
	}{
		{"bool", new(bool), "yes please"},
		{"int", new(int), "1.5"},
		{"int8 overflow", new(int8), "300"},
		{"int16 overflow", new(int16), "32768"},
		{"int32", new(int32), "x"},
		{"int64 overflow", new(int64), "9223372036854775808"},
		{"uint negative", new(uint), "-1"},
		{"uint8 overflow", new(uint8), "256"},
		{"uint16", new(uint16), "x"},
		{"uint32", new(uint32), "x"},
		{"uint64", new(uint64), "x"},
		{"float32 overflow", new(float32), "1e39"},
		{"float64", new(float64), "abc"},
		{"empty int", new(int), ""},
		{"text unmarshaler", new(scalarTestColor), "green"},
		{"time", new(time.Time), "yesterday"},
		{"pointer", new(*int), "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)
			before := reflect.ValueOf(tt.ptr).Elem().Interface()

			err := setScalar(reflect.ValueOf(tt.ptr).Elem(), tt.raw)

			ass.ErrorIs(err, errInvalidScalar)
			ass.Equal(before, reflect.ValueOf(tt.ptr).Elem().Interface())
		})
	}
}

func TestSetScalar_NilPointerIsAllocated(t *testing.T) {
	ass := assert.New(t)
	var p *int

	err := setScalar(reflect.ValueOf(&p).Elem(), "7")

	ass.NoError(err)
	if ass.NotNil(p) {
		ass.Equal(7, *p)
	}
}

func TestSetScalar_PointerToTextUnmarshaler(t *testing.T) {
	ass := assert.New(t)
	var p *scalarTestColor

	err := setScalar(reflect.ValueOf(&p).Elem(), "red")

	ass.NoError(err)
	if ass.NotNil(p) {
		ass.Equal(scalarTestColor(1), *p)
	}
}

func TestSetScalar_UnsupportedKind(t *testing.T) {
	tests := []struct {
		name string
		ptr  any
	}{
		{"struct", new(struct{ A int })},
		{"chan", new(chan int)},
		{"func", new(func())},
		{"map", new(map[string]string)},
		{"slice", new([]string)},
		{"complex", new(complex128)},
		{"interface", new(any)},
		{"pointer to struct", new(*struct{ A int })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)

			err := setScalar(reflect.ValueOf(tt.ptr).Elem(), "x")

			ass.Error(err)
			ass.NotErrorIs(err, errInvalidScalar)
		})
	}
}

// scalarTestKinds has one field per supported kind. The same shape is bound from each source.
type scalarTestKinds struct {
	S   string           `goReq:"s"`
	B   bool             `goReq:"b"`
	I   int              `goReq:"i"`
	I8  int8             `goReq:"i8"`
	I16 int16            `goReq:"i16"`
	I32 int32            `goReq:"i32"`
	I64 int64            `goReq:"i64"`
	U   uint             `goReq:"u"`
	U8  uint8            `goReq:"u8"`
	U16 uint16           `goReq:"u16"`
	U32 uint32           `goReq:"u32"`
	U64 uint64           `goReq:"u64"`
	F32 float32          `goReq:"f32"`
	F64 float64          `goReq:"f64"`
	C   scalarTestColor  `goReq:"c"`
	T   time.Time        `goReq:"t"`
	P   *int             `goReq:"p"`
	PC  *scalarTestColor `goReq:"pc"`
}

var scalarTestNames = []string{"s", "b", "i", "i8", "i16", "i32", "i64", "u", "u8", "u16", "u32", "u64",
	"f32", "f64", "c", "t", "p", "pc"}

var scalarTestValid = map[string]string{
	"s": "abc", "b": "true", "i": "-1", "i8": "-8", "i16": "16", "i32": "32", "i64": "64",
	"u": "1", "u8": "8", "u16": "16", "u32": "32", "u64": "64", "f32": "1.5", "f64": "2.5",
	"c": "red", "t": "2026-11-30T12:00:00Z", "p": "7", "pc": "blue",
}

// Every name but "s" is invalid, since any string is a valid string.
var scalarTestInvalid = map[string]string{
	"s": "abc", "b": "maybe", "i": "x", "i8": "300", "i16": "x", "i32": "x", "i64": "x",
	"u": "-1", "u8": "256", "u16": "x", "u32": "x", "u64": "x", "f32": "x", "f64": "x",
	"c": "green", "t": "x", "p": "x", "pc": "green",
}

func assertScalarTestKindsBound(ass *assert.Assertions, got scalarTestKinds) {
	ass.Equal("abc", got.S)
	ass.True(got.B)
	ass.Equal(-1, got.I)
	ass.Equal(int8(-8), got.I8)
	ass.Equal(int16(16), got.I16)
	ass.Equal(int32(32), got.I32)
	ass.Equal(int64(64), got.I64)
	ass.Equal(uint(1), got.U)
	ass.Equal(uint8(8), got.U8)
	ass.Equal(uint16(16), got.U16)
	ass.Equal(uint32(32), got.U32)
	ass.Equal(uint64(64), got.U64)
	ass.Equal(float32(1.5), got.F32)
	ass.Equal(2.5, got.F64)
	ass.Equal(scalarTestColor(1), got.C)
	ass.Equal(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), got.T)
	if ass.NotNil(got.P) {
		ass.Equal(7, *got.P)
	}
	if ass.NotNil(got.PC) {
		ass.Equal(scalarTestColor(2), *got.PC)
	}
}

type scalarTestRequest struct {
	Header scalarTestKinds `goReq:"header"`
	Path   scalarTestKinds `goReq:"path"`
	Query  scalarTestKinds `goReq:"query"`
}

const scalarTestTemplate = "/k/:s/:b/:i/:i8/:i16/:i32/:i64/:u/:u8/:u16/:u32/:u64/:f32/:f64/:c/:t/:p/:pc"

func newScalarTestRequest(values map[string]string) *http.Request {
	path := make([]string, 0, len(scalarTestNames))
	query := make([]string, 0, len(scalarTestNames))
	for _, name := range scalarTestNames {
		path = append(path, values[name])
		query = append(query, name+"="+values[name])
	}
	r := httptest.NewRequest(http.MethodGet, "/k/"+strings.Join(path, "/")+"?"+strings.Join(query, "&"), nil)
	for _, name := range scalarTestNames {
		r.Header.Set(name, values[name])
	}
	return r
}

func bindScalarTestRequest(t *testing.T, cfg Config, values map[string]string) (*scalarTestRequest, []ValidationError, error) {
	t.Helper()
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	target := &scalarTestRequest{}
	ve, err := b.Bind(newScalarTestRequest(values), target, &BindOptions{URLTemplate: scalarTestTemplate})
	return target, ve, err
}

func TestBind_EveryScalarKindBindsFromEachSource(t *testing.T) {
	ass := assert.New(t)

	target, ve, err := bindScalarTestRequest(t, Config{}, scalarTestValid)

	ass.NoError(err)
	ass.Empty(ve)
	assertScalarTestKindsBound(ass, target.Header)
	assertScalarTestKindsBound(ass, target.Path)
	assertScalarTestKindsBound(ass, target.Query)
}

func TestBind_EveryScalarKindReportsTypeErrorFromEachSource(t *testing.T) {
	ass := assert.New(t)
	wrong := scalarTestNames[1:]

	_, ve, err := bindScalarTestRequest(t, Config{}, scalarTestInvalid)

	ass.NoError(err)
	if !ass.Len(ve, 3*len(wrong)) {
		return
	}
	// Containers are decoded in struct order: header, then path, then query.
	var headers, pathParams, queryParams []string
	for i, v := range ve {
		ass.Equal(typeTag, v.Tag)
		ass.Empty(v.Source.Pointer)
		switch i / len(wrong) {
		case 0:
			ass.Empty(v.Source.Parameter)
			ass.Equal(v.Source.Header, v.Field)
			headers = append(headers, v.Field)
		case 1:
			ass.Equal(v.Source.Parameter, v.Field)
			pathParams = append(pathParams, v.Field)
		default:
			ass.Equal(v.Source.Parameter, v.Field)
			queryParams = append(queryParams, v.Field)
		}
	}
	ass.Equal(wrong, headers)
	ass.Equal(wrong, pathParams)
	ass.ElementsMatch(wrong, queryParams)
}

func TestBind_ScalarTypeErrorSkipsValidation(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Header struct {
			UserID string `goReq:"X-User-Id" validate:"required"`
		} `goReq:"header"`
		Query struct {
			Page struct {
				Number int `validate:"min=1"`
			}
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodGet, "/?page[number]=x", nil)

	ve, err := b.Bind(r, &request{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(typeTag, ve[0].Tag)
		ass.Equal("page[number]", ve[0].Source.Parameter)
		ass.Equal("number", ve[0].Field)
		ass.Equal("Key: 'page[number]' Error:Field validation for 'number' failed on the 'type' tag", ve[0].Detail)
	}
}

func TestBind_ScalarTypeErrorDetailFunc(t *testing.T) {
	ass := assert.New(t)
	var got ValidationError
	type request struct {
		Header struct {
			Count int `goReq:"X-Count"`
		} `goReq:"header"`
	}
	b, err := New(Config{DetailFunc: func(e ValidationError) string {
		got = e
		return "bad " + e.Field
	}})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Count", "x")

	ve, err := b.Bind(r, &request{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("bad X-Count", ve[0].Detail)
		ass.Equal("X-Count", ve[0].Source.Header)
	}
	ass.Equal("Key: 'X-Count' Error:Field validation for 'X-Count' failed on the 'type' tag", got.Detail)
}

func TestBind_BoolQueryFieldBindsInsteadOfPanicking(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Active bool `goReq:"active"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	target := &request{}

	ve, err := b.Bind(httptest.NewRequest(http.MethodGet, "/?active=true", nil), target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.True(target.Query.Active)
}

func TestBind_InvalidIntHeaderReportsTypeErrorInsteadOfZero(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Header struct {
			Count int `goReq:"X-Count"`
		} `goReq:"header"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Count", "ten")

	ve, err := b.Bind(r, &request{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(typeTag, ve[0].Tag)
		ass.Equal("X-Count", ve[0].Source.Header)
	}
}

func TestBind_InvalidIntPathParamReportsTypeErrorInsteadOfZero(t *testing.T) {
	ass := assert.New(t)
	b, err := New(Config{})
	ass.NoError(err)

	ve, err := b.Bind(httptest.NewRequest(http.MethodPost, "/items/ten", strings.NewReader(`{}`)),
		&binderTestRequest{}, &BindOptions{URLTemplate: "/items/:id"})

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(typeTag, ve[0].Tag)
		ass.Equal("id", ve[0].Source.Parameter)
	}
}

func TestBind_InvalidFloatQueryReportsTypeError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Ratio float64 `goReq:"ratio"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)

	ve, err := b.Bind(httptest.NewRequest(http.MethodGet, "/?ratio=abc", nil), &request{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(typeTag, ve[0].Tag)
		ass.Equal("ratio", ve[0].Source.Parameter)
	}
}

func TestBind_QuerySliceElementsConverted(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			IDs  []int          `goReq:"ids"`
			Tags scalarTestTags `goReq:"tags"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	target := &request{}

	ve, err := b.Bind(httptest.NewRequest(http.MethodGet, "/?ids=1,2,3&tags=a,b", nil), target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal([]int{1, 2, 3}, target.Query.IDs)
	ass.Equal(scalarTestTags{"a", "b"}, target.Query.Tags)
}

func TestBind_QuerySliceElementTypeError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			IDs []int `goReq:"ids"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)

	ve, err := b.Bind(httptest.NewRequest(http.MethodGet, "/?ids=1,x", nil), &request{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(typeTag, ve[0].Tag)
		ass.Equal("ids", ve[0].Source.Parameter)
	}
}

func TestBind_HeaderSliceElementsConverted(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Header struct {
			Versions []int `goReq:"X-Version"`
		} `goReq:"header"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Add("X-Version", "1")
	r.Header.Add("X-Version", "2")
	target := &request{}

	ve, err := b.Bind(r, target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal([]int{1, 2}, target.Header.Versions)
}

func TestBind_QueryMapValueConverted(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Filter map[scalarTestName]int `goReq:"filter"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	target := &request{}

	ve, err := b.Bind(httptest.NewRequest(http.MethodGet, "/?filter[min]=3", nil), target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal(map[scalarTestName]int{"min": 3}, target.Query.Filter)
}

func TestBind_QueryMapValueTypeError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Filter map[string]int `goReq:"filter"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)

	ve, err := b.Bind(httptest.NewRequest(http.MethodGet, "/?filter[min]=x", nil), &request{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("filter[min]", ve[0].Source.Parameter)
		ass.Equal("filter", ve[0].Field)
	}
}

func TestBind_UnsupportedScalarKindIsServerError(t *testing.T) {
	tests := []struct {
		name   string
		target any
		req    *http.Request
	}{
		{
			name: "header",
			target: &struct {
				Header struct {
					C chan int `goReq:"X-C"`
				} `goReq:"header"`
			}{},
			req: func() *http.Request {
				r := httptest.NewRequest(http.MethodGet, "/", nil)
				r.Header.Set("X-C", "1")
				return r
			}(),
		},
		{
			name: "path",
			target: &struct {
				Path struct {
					M map[string]string `goReq:"id"`
				} `goReq:"path"`
			}{},
			req: httptest.NewRequest(http.MethodGet, "/items/1", nil),
		},
		{
			name: "query",
			target: &struct {
				Query struct {
					F func() `goReq:"f"`
				} `goReq:"query"`
			}{},
			req: httptest.NewRequest(http.MethodGet, "/?f=1", nil),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ass := assert.New(t)
			b, err := New(Config{})
			ass.NoError(err)

			ve, err := b.Bind(tt.req, tt.target, &BindOptions{URLTemplate: "/items/:id"})

			ass.Error(err)
			ass.NotErrorIs(err, errInvalidScalar)
			ass.Nil(ve)
		})
	}
}

func TestBind_NilURLWithQueryContainerBindsNothing(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Page int `goReq:"page"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodGet, "/?page=2", nil)
	r.URL = nil
	target := &request{}

	ve, err := b.Bind(r, target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Zero(target.Query.Page)
}

func TestBind_NilURLWithPathContainerIsServerError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Path struct {
			ID string `goReq:"id"`
		} `goReq:"path"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodGet, "/items/1", nil)
	r.URL = nil

	ve, err := b.Bind(r, &request{}, &BindOptions{URLTemplate: "/items/:id"})

	ass.Error(err)
	ass.Nil(ve)
}

func TestUnmarshal_ScalarTypeErrorIsError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Page int `goReq:"page"`
		} `goReq:"query"`
	}
	r := httptest.NewRequest(http.MethodGet, "/?page=x", nil)

	err := Unmarshal(*r, &request{}, "")

	ass.EqualError(err, "Key: 'page' Error:Field validation for 'page' failed on the 'type' tag")
}

func TestBind_QueryMapWithUnassignableInterfaceIsServerError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Filter map[string]error `goReq:"filter"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)

	ve, err := b.Bind(httptest.NewRequest(http.MethodGet, "/?filter[a]=x", nil), &request{}, nil)

	ass.Error(err)
	ass.Nil(ve)
}

func TestBind_ConversionFailuresCollectedWithBodyTypeError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			Page int `goReq:"page"`
		} `goReq:"query"`
		Body struct {
			Count int `json:"count"`
		} `goReq:"body"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodPost, "/?page=x", strings.NewReader(`{"count":"x"}`))

	ve, err := b.Bind(r, &request{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 2) {
		ass.Equal("page", ve[0].Source.Parameter)
		ass.Equal("/count", ve[1].Source.Pointer)
	}
}
