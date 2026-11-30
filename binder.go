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
	"reflect"

	"github.com/go-playground/validator/v10"
)

// Config holds the settings a Binder is built with. It is read once by New.
type Config struct {
	// CustomValidations maps validation tags to their functions.
	CustomValidations map[string]validator.Func

	// RegisterValidator, when set, is called by New with the binder's validator so callers can
	// register struct-level validations, aliases or anything else the validator supports.
	// A non-nil error makes New fail with that error.
	RegisterValidator func(*validator.Validate) error

	// DetailFunc, when set, builds the Detail of every validation failure. It receives the
	// ValidationError with Tag, Param, Field and Source filled in, and Detail holding the default
	// text, so it can return that for rules it does not reword.
	DetailFunc func(ValidationError) string
}

// BindOptions holds per-request settings for Bind. A nil *BindOptions means all defaults.
type BindOptions struct {
	// URLTemplate is the route template (e.g. "/users/:id") used to extract path parameters.
	URLTemplate string
}

// Binder decodes HTTP requests into structs and validates them. Build one with New and reuse it:
// it is safe for concurrent use.
type Binder struct {
	// The validator caches struct metadata per type, so building it once per process is the point.
	validate   *validator.Validate
	detailFunc func(ValidationError) string
}

// New builds a Binder with a single validator configured from cfg.
func New(cfg Config) (*Binder, error) {
	v := validator.New(validator.WithRequiredStructEnabled())

	// Must happen before the validator is first used, so FieldError.Field() reports wire names.
	v.RegisterTagNameFunc(validatorFieldName)

	for tag, fn := range cfg.CustomValidations {
		if err := v.RegisterValidation(tag, fn); err != nil {
			return nil, fmt.Errorf("error registering validation '%s': %w", tag, err)
		}
	}

	if cfg.RegisterValidator != nil {
		if err := cfg.RegisterValidator(v); err != nil {
			return nil, err
		}
	}

	return &Binder{validate: v, detailFunc: cfg.DetailFunc}, nil
}

// Bind decodes r into target, which must be a pointer to a struct, and validates the result.
//
// Validation failures are returned as violations with a nil error. Any non-nil error means the
// request could not be decoded or the target is unusable; validation is then skipped.
func (b *Binder) Bind(r *http.Request, target any, opts *BindOptions) ([]ValidationError, error) {
	if r == nil {
		return nil, errors.New("request must not be nil")
	}

	var urlTemplate string
	if opts != nil {
		urlTemplate = opts.URLTemplate
	}

	if err := decodeRequest(r, target, urlTemplate); err != nil {
		return nil, err
	}

	return validateStruct(b.validate, target, b.detailFunc)
}

// validatorFieldName names a field for the validator. It only sees the field, not the container
// it sits under, so it relies on goReq tags appearing outside the body and json tags inside it:
// goReq first, then json, then the Go name (an empty result makes the validator use it).
func validatorFieldName(fld reflect.StructField) string {
	if name := tagName(fld, GoReqTag); name != "" && name != "-" {
		return name
	}
	if name := tagName(fld, JSONTag); name != "-" {
		return name
	}
	return ""
}

// decodeRequest dispatches each top-level field of target to the decoder named by its goReq tag.
func decodeRequest(r *http.Request, target any, urlTemplate string) error {
	v := reflect.ValueOf(target)

	if v.Kind() != reflect.Ptr || v.Elem().Kind() != reflect.Struct {
		return errors.New("target must be a pointer to a struct")
	}

	v = v.Elem()
	t := v.Type()

	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)

		switch t.Field(i).Tag.Get(GoReqTag) {
		case HeaderTag:
			if err := decodeHeaders(lowercaseHeaders(r.Header), field); err != nil {
				return err
			}

		case QueryParamTag:
			if err := decodeQueryParams(r.URL.Query(), field); err != nil {
				return err
			}

		case PathParamTag:
			if err := decodePathParams(*r, field, urlTemplate); err != nil {
				return err
			}

		case BodyTag:
			if err := decodeBody(*r, field); err != nil {
				return err
			}
		}
	}

	return nil
}
