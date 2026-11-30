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
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
)

type binderTestRequest struct {
	Header struct {
		UserID string `goReq:"X-User-Id" validate:"required"`
	} `goReq:"header"`
	Path struct {
		ID int `goReq:"id"`
	} `goReq:"path"`
	Body struct {
		Count int `json:"count" validate:"is-even"`
	} `goReq:"body"`
}

func newBinderTestRequest(userID string, id, count int) *http.Request {
	r := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/items/%d", id),
		strings.NewReader(fmt.Sprintf(`{"count":%d}`, count)))
	if userID != "" {
		r.Header.Set("X-User-Id", userID)
	}
	return r
}

func TestNew_Success(t *testing.T) {
	ass := assert.New(t)

	b, err := New(Config{CustomValidations: map[string]validator.Func{"is-even": isEven}})

	ass.NoError(err)
	ass.NotNil(b)
}

func TestNew_BadCustomValidationRegistration(t *testing.T) {
	ass := assert.New(t)

	b, err := New(Config{CustomValidations: map[string]validator.Func{"": isEven}})

	ass.Nil(b)
	ass.ErrorContains(err, "error registering validation")
}

func TestNew_RegisterValidatorIsCalled(t *testing.T) {
	ass := assert.New(t)
	type aliased struct {
		Name string `validate:"short"`
	}
	var received *validator.Validate

	b, err := New(Config{RegisterValidator: func(v *validator.Validate) error {
		received = v
		v.RegisterAlias("short", "max=3")
		return nil
	}})

	ass.NoError(err)
	ass.NotNil(received)
	ass.Error(b.validate.Struct(aliased{Name: "toolong"}))
}

func TestNew_RegisterValidatorErrorPropagates(t *testing.T) {
	ass := assert.New(t)
	hookErr := errors.New("hook failed")

	b, err := New(Config{RegisterValidator: func(*validator.Validate) error { return hookErr }})

	ass.Nil(b)
	ass.ErrorIs(err, hookErr)
}

func TestBind_NilOptions(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Header struct {
			UserID string `goReq:"X-User-Id" validate:"required"`
		} `goReq:"header"`
	}
	b, err := New(Config{})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-User-Id", "u1")
	target := &request{}

	ve, err := b.Bind(r, target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal("u1", target.Header.UserID)
}

func TestBind_UsesURLTemplate(t *testing.T) {
	ass := assert.New(t)
	b, err := New(Config{CustomValidations: map[string]validator.Func{"is-even": isEven}})
	ass.NoError(err)
	target := &binderTestRequest{}

	ve, err := b.Bind(newBinderTestRequest("u1", 42, 2), target, &BindOptions{URLTemplate: "/items/:id"})

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal(42, target.Path.ID)
	ass.Equal(2, target.Body.Count)
}

func TestBind_ValidationFailuresReturnedWithNilError(t *testing.T) {
	ass := assert.New(t)
	b, err := New(Config{CustomValidations: map[string]validator.Func{"is-even": isEven}})
	ass.NoError(err)

	ve, err := b.Bind(newBinderTestRequest("", 1, 3), &binderTestRequest{}, &BindOptions{URLTemplate: "/items/:id"})

	ass.NoError(err)
	ass.Len(ve, 2)
	ass.Equal("X-User-Id", ve[0].Source.Header)
	ass.Equal("/count", ve[1].Source.Pointer)
}

func TestBind_DecodeErrorSkipsValidation(t *testing.T) {
	ass := assert.New(t)
	b, err := New(Config{})
	ass.NoError(err)
	type request struct {
		Body struct {
			Name string `json:"name" validate:"required"`
		} `goReq:"body"`
	}
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{`))

	ve, err := b.Bind(r, &request{}, nil)

	ass.Error(err)
	ass.Nil(ve)
}

func TestBind_NonPointerTarget(t *testing.T) {
	ass := assert.New(t)
	b, err := New(Config{})
	ass.NoError(err)

	ve, err := b.Bind(httptest.NewRequest(http.MethodGet, "/", nil), binderTestRequest{}, nil)

	ass.Nil(ve)
	ass.EqualError(err, "target must be a pointer to a struct")
}

func TestBind_NilRequest(t *testing.T) {
	ass := assert.New(t)
	b, err := New(Config{})
	ass.NoError(err)

	ve, err := b.Bind(nil, &binderTestRequest{}, nil)

	ass.Nil(ve)
	ass.EqualError(err, "request must not be nil")
}

func TestBind_ConcurrentUse(t *testing.T) {
	ass := assert.New(t)
	b, err := New(Config{CustomValidations: map[string]validator.Func{"is-even": isEven}})
	ass.NoError(err)
	opts := &BindOptions{URLTemplate: "/items/:id"}

	const workers = 64
	type outcome struct {
		id         int
		violations int
		err        error
	}
	results := make(chan outcome, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			target := &binderTestRequest{}
			// Odd workers send an odd count, so half the calls must report a violation.
			ve, err := b.Bind(newBinderTestRequest("u1", i, i), target, opts)
			results <- outcome{id: target.Path.ID, violations: len(ve), err: err}
		}(i)
	}
	wg.Wait()
	close(results)

	seen := map[int]bool{}
	for res := range results {
		ass.NoError(res.err)
		ass.Equal(res.id%2, res.violations, "id %d", res.id)
		seen[res.id] = true
	}
	ass.Len(seen, workers)
}

func TestNewCustomValidator_DelegatesToNew(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			Count int `json:"count" validate:"is-even"`
		} `goReq:"body"`
	}
	target := &request{}
	target.Body.Count = 3

	v, err := NewCustomValidator(map[string]validator.Func{"is-even": isEven})
	ass.NoError(err)
	ve, err := v.Validate(target)

	ass.NoError(err)
	ass.Len(ve, 1)
	ass.Equal("/count", ve[0].Source.Pointer)
}

func TestNewCustomValidator_BadRegistration(t *testing.T) {
	ass := assert.New(t)

	v, err := NewCustomValidator(map[string]validator.Func{"": isEven})

	ass.Nil(v)
	ass.ErrorContains(err, "error registering validation")
}

func TestUnmarshalAndValidate_BadRegistration(t *testing.T) {
	ass := assert.New(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	ve, err := UnmarshalAndValidate(*r, &struct{}{}, &Options{
		CustomValidations: map[string]validator.Func{"": isEven},
	})

	ass.Nil(ve)
	ass.ErrorContains(err, "error registering validation")
}

func TestBind_UnregisteredTagOnBodyFieldIsServerError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Body struct {
			N int `json:"n" validate:"nosuchtag"`
		} `goReq:"body"`
	}
	b, err := New(Config{})
	ass.NoError(err)

	ve, err := b.Bind(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"n":1}`)), &request{}, nil)

	ass.Nil(ve)
	if ass.Error(err) {
		ass.Contains(err.Error(), "Undefined validation function 'nosuchtag'")
		ass.NotErrorIs(err, ErrEmptyBody)
		ass.NotErrorIs(err, ErrInvalidJSON)
		ass.NotErrorIs(err, ErrBodyTooLarge)
	}
}

func TestBind_UnregisteredTagOnQueryFieldIsServerError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			N int `goReq:"n" validate:"nosuchtag"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)

	ve, err := b.Bind(httptest.NewRequest(http.MethodGet, "/?n=1", nil), &request{}, nil)

	ass.Nil(ve)
	if ass.Error(err) {
		ass.Contains(err.Error(), "Undefined validation function 'nosuchtag'")
	}
}

func TestBind_UnregisteredTagFailsOnEveryCall(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			N int `goReq:"n" validate:"nosuchtag"`
		} `goReq:"query"`
	}
	b, err := New(Config{})
	ass.NoError(err)

	// The validator must not keep a half-parsed struct after the first failure.
	_, first := b.Bind(httptest.NewRequest(http.MethodGet, "/?n=1", nil), &request{}, nil)
	ve, second := b.Bind(httptest.NewRequest(http.MethodGet, "/?n=1", nil), &request{}, nil)

	ass.Error(first)
	ass.Nil(ve)
	if ass.Error(second) {
		ass.Contains(second.Error(), "Undefined validation function 'nosuchtag'")
	}
}

func TestBind_RegisteredCustomTagStillRuns(t *testing.T) {
	ass := assert.New(t)
	b, err := New(Config{CustomValidations: map[string]validator.Func{"is-even": isEven}})
	ass.NoError(err)

	ve, err := b.Bind(newBinderTestRequest("u1", 1, 3), &binderTestRequest{}, &BindOptions{URLTemplate: "/items/:id"})

	ass.NoError(err)
	if ass.Len(ve, 1) {
		ass.Equal("is-even", ve[0].Tag)
	}
}

func TestBind_OtherValidatorPanicIsNotRecovered(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			N int `goReq:"n" validate:"boom"`
		} `goReq:"query"`
	}
	b, err := New(Config{CustomValidations: map[string]validator.Func{
		"boom": func(validator.FieldLevel) bool { panic("boom") },
	}})
	ass.NoError(err)

	ass.PanicsWithValue("boom", func() {
		_, _ = b.Bind(httptest.NewRequest(http.MethodGet, "/?n=1", nil), &request{}, nil)
	})
}

func TestUnmarshalAndValidate_UnregisteredTagIsServerError(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Query struct {
			N int `goReq:"n" validate:"nosuchtag"`
		} `goReq:"query"`
	}

	ve, err := UnmarshalAndValidate(*httptest.NewRequest(http.MethodGet, "/?n=1", nil), &request{}, nil)

	ass.Nil(ve)
	ass.Error(err)
}
