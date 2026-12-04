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
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
)

type bodyTestInner struct {
	N int `json:"n"`
}

type bodyTestEmbedded struct {
	E int `json:"e"`
}

type bodyTestPayload struct {
	bodyTestEmbedded
	Count int    `json:"count"`
	Name  string `json:"name" validate:"required"`
	Data  []struct {
		Attributes struct {
			SizeBytes int `json:"sizeBytes"`
		} `json:"attributes"`
	} `json:"data"`
	Items   []bodyTestInner          `json:"items"`
	M       map[string]bodyTestInner `json:"m"`
	Dotted  bodyTestInner            `json:"a.b"`
	Escaped bodyTestInner            `json:"a/b~c"`
	P       *bodyTestInner           `json:"p"`
	Raw     json.RawMessage          `json:"raw"`
}

type bodyTestRequest struct {
	Body bodyTestPayload `goReq:"body"`
}

func newBodyRequest(body string) *http.Request {
	return httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
}

func bindPayload(t *testing.T, cfg Config, body string, opts *BindOptions) (*bodyTestRequest, []ValidationError, error) {
	t.Helper()
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	target := &bodyTestRequest{}
	ve, err := b.Bind(newBodyRequest(body), target, opts)
	return target, ve, err
}

func assertOnlySentinel(ass *assert.Assertions, err error, want error) {
	for _, sentinel := range []error{ErrEmptyBody, ErrInvalidJSON, ErrBodyTooLarge} {
		ass.Equal(sentinel == want, errors.Is(err, sentinel), "errors.Is(%v, %v)", err, sentinel)
	}
}

func TestBind_BodyDecoded(t *testing.T) {
	ass := assert.New(t)

	target, ve, err := bindPayload(t, Config{}, `{"name":"x","count":3,"e":4}`, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal(3, target.Body.Count)
	ass.Equal(4, target.Body.E)
}

func TestBind_EmptyBody(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, "", nil)

	ass.Nil(ve)
	assertOnlySentinel(ass, err, ErrEmptyBody)
}

func TestBind_WhitespaceBody(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, " \t\r\n ", nil)

	ass.Nil(ve)
	assertOnlySentinel(ass, err, ErrEmptyBody)
}

func TestBind_NilBody(t *testing.T) {
	ass := assert.New(t)
	b, _ := New(Config{})
	r := newBodyRequest("")
	r.Body = nil

	ve, err := b.Bind(r, &bodyTestRequest{}, nil)

	ass.Nil(ve)
	assertOnlySentinel(ass, err, ErrEmptyBody)
}

func TestBind_TruncatedBody(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, "{", nil)

	ass.Nil(ve)
	assertOnlySentinel(ass, err, ErrInvalidJSON)
}

func TestBind_TrailingGarbage(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, "{}x", nil)

	ass.Nil(ve)
	assertOnlySentinel(ass, err, ErrInvalidJSON)
	var syntaxErr *json.SyntaxError
	ass.ErrorAs(err, &syntaxErr)
}

func TestBind_TrailingSecondValue(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, "{} {}", nil)

	ass.Nil(ve)
	assertOnlySentinel(ass, err, ErrInvalidJSON)
}

func TestBind_TrailingGarbageWinsOverTypeError(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, `{"count":"x"}x`, nil)

	ass.Nil(ve)
	assertOnlySentinel(ass, err, ErrInvalidJSON)
}

func TestBind_WrongTypedMember(t *testing.T) {
	ass := assert.New(t)

	target, ve, err := bindPayload(t, Config{}, `{"count":"x"}`, nil)

	// The missing required name is not reported: rules do not run on a rejected body.
	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("type", ve[0].Tag)
		ass.Equal("count", ve[0].Field)
		ass.Equal("/count", ve[0].Source.Pointer)
		ass.Empty(ve[0].Source.Parameter)
		ass.Empty(ve[0].Source.Header)
		ass.Equal("Key: '/count' Error:Field validation for 'count' failed on the 'type' tag", ve[0].Detail)
	}
	ass.Equal(0, target.Body.Count)
}

func TestBind_WrongTypedMemberDetailFunc(t *testing.T) {
	ass := assert.New(t)
	cfg := Config{DetailFunc: func(e ValidationError) string { return e.Tag + " at " + e.Source.Pointer }}

	_, ve, err := bindPayload(t, cfg, `{"count":"x"}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("type at /count", ve[0].Detail)
	}
}

func TestBind_WrongTypedMemberInNestedStructPointer(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, `{"p":{"n":"x"}}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/p/n", ve[0].Source.Pointer)
		ass.Equal("n", ve[0].Field)
	}
}

// The classic encoding/json leaves slice indexes out of the field path, so the pointer has none
// either. The v2-backed one (default from Go 1.27) includes them.
func TestBind_WrongTypedMemberInSlice(t *testing.T) {
	ass := assert.New(t)
	want := "/data/attributes/sizeBytes"
	if typeErrorPathsIndexed() {
		want = "/data/0/attributes/sizeBytes"
	}

	_, ve, err := bindPayload(t, Config{}, `{"data":[{"attributes":{"sizeBytes":"x"}}]}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(want, ve[0].Source.Pointer)
		ass.Equal("sizeBytes", ve[0].Field)
	}
}

// The classic encoding/json leaves map keys out of the field path, so the pointer stops at the
// map. The v2-backed one includes them.
func TestBind_WrongTypedMemberInMap(t *testing.T) {
	ass := assert.New(t)
	wantPointer, wantField := "/m", "m"
	if typeErrorPathsIndexed() {
		wantPointer, wantField = "/m/k/n", "n"
	}

	_, ve, err := bindPayload(t, Config{}, `{"m":{"k":{"n":"x"}}}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal(wantPointer, ve[0].Source.Pointer)
		ass.Equal(wantField, ve[0].Field)
	}
}

func TestBind_WrongTypedMemberWithEscapedName(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, `{"a/b~c":{"n":"x"}}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/a~1b~0c/n", ve[0].Source.Pointer)
	}
}

func TestBind_WrongTypedMemberWithDottedName(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, `{"a.b":{"n":"x"}}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/a.b/n", ve[0].Source.Pointer)
	}
}

func TestBind_WrongTypedMemberOfEmbeddedStruct(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, `{"e":"x"}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/e", ve[0].Source.Pointer)
		ass.Equal("e", ve[0].Field)
	}
}

func TestBind_WrongTypedRootValue(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{}, `5`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("type", ve[0].Tag)
		ass.Empty(ve[0].Source.Pointer)
		ass.Empty(ve[0].Field)
	}
}

var (
	payloadType = reflect.TypeOf(bodyTestPayload{})
	intType     = reflect.TypeOf(0)
)

func TestTypeErrorTokens_LeadingDotStripped(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"p", "n"}, typeErrorTokens(payloadType, ".p.n", intType, false))
}

func TestTypeErrorTokens_UnresolvableFallsBackToSplit(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"count", "x", "y"}, typeErrorTokens(payloadType, "count.x.y", intType, false))
	ass.Equal([]string{"nope", "x"}, typeErrorTokens(payloadType, "nope.x", intType, false))
}

func TestTypeErrorTokens_ClassicSliceHasNoIndex(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"items", "n"}, typeErrorTokens(payloadType, "items.n", intType, false))
}

func TestTypeErrorTokens_ClassicMapStopsAtMap(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"m"}, typeErrorTokens(payloadType, "m.n", intType, false))
}

func TestTypeErrorTokens_ClassicEmbeddedGoNameSkipped(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"e"}, typeErrorTokens(payloadType, "bodyTestEmbedded.e", intType, false))
}

func TestTypeErrorTokens_IndexedSliceKeepsIndex(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"items", "3", "n"}, typeErrorTokens(payloadType, "items.3.n", intType, true))
}

func TestTypeErrorTokens_IndexedSliceWithoutIndexFallsBackToSplit(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"items", "n"}, typeErrorTokens(payloadType, "items.n", intType, true))
}

func TestTypeErrorTokens_IndexedNameUnescaped(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"a/b~c", "n"}, typeErrorTokens(payloadType, "a~1b~0c.n", intType, true))
}

func TestTypeErrorTokens_IndexedFallbackUnescaped(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"nope/x", "y"}, typeErrorTokens(payloadType, "nope~1x.y", intType, true))
}

// The key "k.n" is not escaped for ".", so it is found by the only split whose remainder ends at
// the failed type: "k.n" + "n" ends at int, while "k" + "n.n" does not resolve and "k.n.n" + ""
// ends at the struct.
func TestTypeErrorTokens_IndexedMapKeyWithDotResolvedByFailedType(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"m", "k.n", "n"}, typeErrorTokens(payloadType, "m.k.n.n", intType, true))
}

func TestTypeErrorTokens_IndexedMapKeyUnescaped(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"m", "a/b", "n"}, typeErrorTokens(payloadType, "m.a~1b.n", intType, true))
}

func TestTypeErrorTokens_IndexedMapValueItselfFailed(t *testing.T) {
	ass := assert.New(t)

	failed := reflect.TypeOf(bodyTestInner{})
	ass.Equal([]string{"m", "k.n"}, typeErrorTokens(payloadType, "m.k.n", failed, true))
}

func TestTypeErrorTokens_IndexedMapWithoutFailedTypeStopsAtMap(t *testing.T) {
	ass := assert.New(t)

	ass.Equal([]string{"m"}, typeErrorTokens(payloadType, "m.k.n", nil, true))
}

func TestBind_UnknownMemberIgnoredByDefault(t *testing.T) {
	ass := assert.New(t)

	target, ve, err := bindPayload(t, Config{}, `{"name":"x","zz":1}`, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("x", target.Body.Name)
}

func TestBind_UnknownMemberDisallowed(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{DisallowUnknownFields: true}, `{"name":"x","zz":1}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("unknown", ve[0].Tag)
		ass.Equal("zz", ve[0].Field)
		ass.Equal("/zz", ve[0].Source.Pointer)
		ass.Equal("Key: '/zz' Error:Field validation for 'zz' failed on the 'unknown' tag", ve[0].Detail)
	}
}

func TestBind_UnknownMemberInSliceElement(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{DisallowUnknownFields: true}, `{"items":[{"n":1},{"n":2,"z/z":1}]}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/items/1/z~1z", ve[0].Source.Pointer)
		ass.Equal("z/z", ve[0].Field)
	}
}

func TestBind_UnknownMemberInMapValue(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{DisallowUnknownFields: true}, `{"m":{"k":{"zz":1}}}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/m/k/zz", ve[0].Source.Pointer)
	}
}

// The walk must match members the way encoding/json does: case-insensitively, through embedded
// structs, and not inside a value that decodes itself.
func TestBind_UnknownMemberAfterAcceptedMembers(t *testing.T) {
	ass := assert.New(t)

	_, ve, err := bindPayload(t, Config{DisallowUnknownFields: true}, `{"COUNT":1,"e":2,"raw":{"zz":1},"zz":2}`, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/zz", ve[0].Source.Pointer)
	}
}

func TestUnknownFieldName_MatchesDecoderMessage(t *testing.T) {
	ass := assert.New(t)
	dec := json.NewDecoder(strings.NewReader(`{"we\"ird":1}`))
	dec.DisallowUnknownFields()

	name, ok := unknownFieldName(dec.Decode(&struct{}{}))

	ass.True(ok)
	ass.Equal(`we"ird`, name)
}

func TestUnknownFieldName_OtherError(t *testing.T) {
	ass := assert.New(t)

	_, ok := unknownFieldName(errors.New("boom"))

	ass.False(ok)
}

func TestUnknownMemberTokens_NotFound(t *testing.T) {
	ass := assert.New(t)

	tokens, found := unknownMemberTokens([]byte(`{"count":1,"items":[{"n":1}]}`), reflect.TypeOf(bodyTestPayload{}), "zz")

	ass.False(found)
	ass.Nil(tokens)
}

func TestBind_BodyWithinMaxBodyBytes(t *testing.T) {
	ass := assert.New(t)
	body := `{"name":"x"}`

	target, ve, err := bindPayload(t, Config{MaxBodyBytes: int64(len(body))}, body, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("x", target.Body.Name)
}

func TestBind_BodyOverMaxBodyBytes(t *testing.T) {
	ass := assert.New(t)
	body := `{"name":"x"}`

	_, ve, err := bindPayload(t, Config{MaxBodyBytes: int64(len(body) - 1)}, body, nil)

	ass.Nil(ve)
	assertOnlySentinel(ass, err, ErrBodyTooLarge)
}

func TestBind_BodyReadFails(t *testing.T) {
	ass := assert.New(t)
	b, _ := New(Config{})
	r := newBodyRequest("")
	r.Body = io.NopCloser(iotest.ErrReader(errors.New("connection reset")))

	ve, err := b.Bind(r, &bodyTestRequest{}, nil)

	ass.Nil(ve)
	ass.ErrorContains(err, "connection reset")
	assertOnlySentinel(ass, err, nil)
}

func TestBind_RestoreBody(t *testing.T) {
	ass := assert.New(t)
	b, _ := New(Config{})
	body := `{"name":"x"}`
	r := newBodyRequest(body)

	_, err := b.Bind(r, &bodyTestRequest{}, &BindOptions{RestoreBody: true})

	ass.NoError(err)
	again, _ := io.ReadAll(r.Body)
	ass.Equal(body, string(again))
}

func TestBind_BodyNotRestoredByDefault(t *testing.T) {
	ass := assert.New(t)
	b, _ := New(Config{})
	r := newBodyRequest(`{"name":"x"}`)

	_, err := b.Bind(r, &bodyTestRequest{}, nil)

	ass.NoError(err)
	again, _ := io.ReadAll(r.Body)
	ass.Empty(again)
}

func TestBind_EmptyBodyIsZeroStillValidates(t *testing.T) {
	ass := assert.New(t)

	target, ve, err := bindPayload(t, Config{}, "", &BindOptions{EmptyBodyIsZero: true})

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("required", ve[0].Tag)
		ass.Equal("/name", ve[0].Source.Pointer)
	}
	ass.Equal(bodyTestPayload{}, target.Body)
}

func TestBind_OmitemptyBodyTagAllowsEmptyBody(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			Name string `json:"name" validate:"required"`
		} `goReq:"body,omitempty"`
	}
	b, _ := New(Config{})

	ve, err := b.Bind(newBodyRequest(""), &request{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/name", ve[0].Source.Pointer)
	}
}

func TestBind_OmitemptyBodyTagStillDecodes(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			Name string `json:"name"`
		} `goReq:"body,omitempty"`
	}
	b, _ := New(Config{})
	target := &request{}

	ve, err := b.Bind(newBodyRequest(`{"name":"x"}`), target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("x", target.Body.Name)
}

type bodyPointerRequest struct {
	Body *struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	} `goReq:"body"`
}

func TestBind_NilPointerBodyContainerIsAllocated(t *testing.T) {
	ass := assert.New(t)
	b, _ := New(Config{})
	target := &bodyPointerRequest{}

	ve, err := b.Bind(newBodyRequest(`{"name":"x"}`), target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	if ass.NotNil(target.Body) {
		ass.Equal("x", target.Body.Name)
	}
}

func TestBind_NonNilPointerBodyContainerIsReplacedInPlace(t *testing.T) {
	ass := assert.New(t)
	b, _ := New(Config{})
	target := &bodyPointerRequest{}
	target.Body = &struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}{Name: "old", Count: 7}
	original := target.Body

	ve, err := b.Bind(newBodyRequest(`{"name":"x"}`), target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Same(original, target.Body)
	ass.Equal("x", target.Body.Name)
	ass.Equal(0, target.Body.Count)
}

func TestBind_NilPointerBodyContainerEmptyBodyIsZero(t *testing.T) {
	ass := assert.New(t)
	b, _ := New(Config{})
	target := &bodyPointerRequest{}

	_, err := b.Bind(newBodyRequest(""), target, &BindOptions{EmptyBodyIsZero: true})

	ass.NoError(err)
	ass.NotNil(target.Body)
}

func TestBind_PointerBodyContainerUntouchedOnTypeError(t *testing.T) {
	ass := assert.New(t)
	b, _ := New(Config{})
	target := &bodyPointerRequest{}

	ve, err := b.Bind(newBodyRequest(`{"count":"x"}`), target, nil)

	ass.NoError(err)
	ass.Len(ve, 1)
	ass.Nil(target.Body)
}

func TestBind_BodyContainerNotAStruct(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body []string `goReq:"body"`
	}
	b, _ := New(Config{})

	ve, err := b.Bind(newBodyRequest(`["x"]`), &request{}, nil)

	ass.Nil(ve)
	ass.ErrorContains(err, "container must be a struct or a pointer to a struct")
	assertOnlySentinel(ass, err, nil)
}

func TestBind_BodyReadOnceForTwoContainers(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		First struct {
			Name string `json:"name"`
		} `goReq:"body"`
		Second *struct {
			Name string `json:"name"`
		} `goReq:"body"`
	}
	b, _ := New(Config{})
	target := &request{}

	_, err := b.Bind(newBodyRequest(`{"name":"x"}`), target, nil)

	ass.NoError(err)
	ass.Equal("x", target.First.Name)
	if ass.NotNil(target.Second) {
		ass.Equal("x", target.Second.Name)
	}
}

func TestUnmarshal_WrongTypedMemberIsError(t *testing.T) {
	ass := assert.New(t)
	target := &bodyTestRequest{}

	err := Unmarshal(*newBodyRequest(`{"count":"x"}`), target, "")

	ass.EqualError(err, "Key: '/count' Error:Field validation for 'count' failed on the 'type' tag")
}

func TestUnmarshal_EmptyBodyIsSentinel(t *testing.T) {
	ass := assert.New(t)

	err := Unmarshal(*newBodyRequest(""), &bodyTestRequest{}, "")

	assertOnlySentinel(ass, err, ErrEmptyBody)
}

func TestUnmarshalAndValidate_WrongTypedMemberIsViolation(t *testing.T) {
	ass := assert.New(t)

	ve, err := UnmarshalAndValidate(*newBodyRequest(`{"count":"x"}`), &bodyTestRequest{}, nil)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/count", ve[0].Source.Pointer)
	}
}

func TestUnmarshalAndValidate_InvalidJSONIsSentinel(t *testing.T) {
	ass := assert.New(t)

	ve, err := UnmarshalAndValidate(*httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString("{")), &bodyTestRequest{}, nil)

	ass.Nil(ve)
	assertOnlySentinel(ass, err, ErrInvalidJSON)
}

type jsonAPIUploadRequest struct {
	Body struct {
		Data struct {
			Type       string `json:"type" validate:"eq=uploads"`
			Attributes struct {
				FileName  string `json:"fileName" validate:"required"`
				SizeBytes int64  `json:"sizeBytes" validate:"gt=0"`
			} `json:"attributes"`
		} `json:"data"`
	} `goReq:"body"`
}

func bindJSONAPIUpload(t *testing.T, body string) ([]ValidationError, error) {
	t.Helper()
	b, err := New(Config{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	r := httptest.NewRequest(http.MethodPost, "/uploads", strings.NewReader(body))
	return b.Bind(r, &jsonAPIUploadRequest{}, nil)
}

// A JSON:API document needs no special casing: rule failures point into data/attributes.
func TestBind_JSONAPIRuleFailurePointsIntoAttributes(t *testing.T) {
	ass := assert.New(t)

	ve, err := bindJSONAPIUpload(t, `{"data":{"type":"uploads","attributes":{"fileName":"a.pdf","sizeBytes":0}}}`)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/data/attributes/sizeBytes", ve[0].Source.Pointer)
		ass.Equal("sizeBytes", ve[0].Field)
		ass.Equal("gt", ve[0].Tag)
		ass.Equal("0", ve[0].Param)
	}
}

func TestBind_JSONAPIWrongTypedMemberPointsIntoAttributes(t *testing.T) {
	ass := assert.New(t)

	ve, err := bindJSONAPIUpload(t, `{"data":{"type":"uploads","attributes":{"fileName":"a.pdf","sizeBytes":"big"}}}`)

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("/data/attributes/sizeBytes", ve[0].Source.Pointer)
		ass.Equal("sizeBytes", ve[0].Field)
		ass.Equal("type", ve[0].Tag)
	}
}

// With nested maps, "a.b.c" reads as key "a" then "b.c", or key "a.b" then "c". Both end at int,
// so the key cannot be told apart and the pointer stops at the outer map.
func TestTypeErrorTokens_IndexedAmbiguousMapKeyStopsAtMap(t *testing.T) {
	ass := assert.New(t)

	type nested struct {
		M map[string]map[string]int `json:"m"`
	}
	ass.Equal([]string{"m"}, typeErrorTokens(reflect.TypeOf(nested{}), "m.a.b.c", intType, true))
}
