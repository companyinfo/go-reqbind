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
	"strings"

	"github.com/go-playground/validator/v10"
)

// Config configures a Binder; see New.
type Config struct {
	// CustomValidations maps validation tags to their functions.
	CustomValidations map[string]validator.Func

	// RegisterValidator lets callers set up the validator further, e.g. struct-level validations.
	RegisterValidator func(*validator.Validate) error

	// DetailFunc overrides the Detail text of every violation. Detail holds the default text when
	// it is called.
	DetailFunc func(ValidationError) string

	// MaxBodyBytes caps the request body size (ErrBodyTooLarge). Zero means no limit.
	MaxBodyBytes int64

	// DisallowUnknownFields reports body members that match no field, with Tag "unknown".
	DisallowUnknownFields bool

	// Defaults lets this Binder replace the default tags of request structs, e.g. with values from
	// the deployment's settings. Build each entry with DefaultsFor. A request value still wins.
	Defaults []TypeDefaults
}

// BindOptions holds per-request settings for Bind. nil means defaults.
type BindOptions struct {
	// PathParam returns a path parameter by name, e.g. gin's ctx.Param. It takes precedence over
	// URLTemplate.
	PathParam func(name string) string

	// URLTemplate is the route template, e.g. "/users/:id", used to read path parameters from
	// r.URL.Path when PathParam is nil.
	URLTemplate string

	// RestoreBody puts the body back on r.Body after Bind reads it.
	RestoreBody bool

	// EmptyBodyIsZero binds an empty body as the zero value instead of returning ErrEmptyBody.
	// goReq:"body,omitempty" does the same for a single field.
	EmptyBodyIsZero bool

	// DisallowUnknownQuery reports query keys that match no field, with Tag "unknown". Malformed
	// keys, e.g. "a[", are always reported, with Tag "malformed".
	DisallowUnknownQuery bool
}

// decodeSettings is everything the decoders need from Config and BindOptions.
type decodeSettings struct {
	pathParam             func(name string) string
	urlTemplate           string
	maxBodyBytes          int64
	disallowUnknownFields bool
	restoreBody           bool
	emptyBodyIsZero       bool
	disallowUnknownQuery  bool
	detailFunc            func(ValidationError) string
	defaults              map[reflect.Type]func(any)
}

// Binder decodes HTTP requests into structs and validates them. Build one with New and reuse it;
// it is safe for concurrent use.
type Binder struct {
	validate              *validator.Validate
	detailFunc            func(ValidationError) string
	maxBodyBytes          int64
	disallowUnknownFields bool
	defaults              map[reflect.Type]func(any)
}

// New builds a Binder from cfg.
func New(cfg Config) (*Binder, error) {
	defaults, err := typeDefaults(cfg.Defaults)
	if err != nil {
		return nil, err
	}

	v := validator.New(validator.WithRequiredStructEnabled())

	// Must be registered before the validator is first used.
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

	return &Binder{
		validate:              v,
		detailFunc:            cfg.DetailFunc,
		maxBodyBytes:          cfg.MaxBodyBytes,
		disallowUnknownFields: cfg.DisallowUnknownFields,
		defaults:              defaults,
	}, nil
}

// Bind decodes r into target, a pointer to a struct, and validates it.
//
// Client mistakes (failed rules, values of the wrong type, unknown or malformed keys) are returned
// as violations with a nil error. ErrEmptyBody, ErrInvalidJSON and ErrBodyTooLarge mean the body
// could not be read. Any other error is a mistake in the target type or the route setup.
func (b *Binder) Bind(r *http.Request, target any, opts *BindOptions) ([]ValidationError, error) {
	if r == nil {
		return nil, errors.New("request must not be nil")
	}

	s := decodeSettings{
		maxBodyBytes:          b.maxBodyBytes,
		disallowUnknownFields: b.disallowUnknownFields,
		detailFunc:            b.detailFunc,
		defaults:              b.defaults,
	}
	if opts != nil {
		s.pathParam = opts.PathParam
		s.urlTemplate = opts.URLTemplate
		s.restoreBody = opts.RestoreBody
		s.emptyBodyIsZero = opts.EmptyBodyIsZero
		s.disallowUnknownQuery = opts.DisallowUnknownQuery
	}

	violations, names, err := decodeRequest(r, target, s)
	if err != nil {
		return nil, err
	}
	if len(violations) > 0 {
		return violations, nil
	}

	return b.validateTarget(target, names)
}

// undefinedValidationPrefix starts the validator's panic message for an unregistered tag.
const undefinedValidationPrefix = "Undefined validation function"

// validateTarget runs the binder's validator on target.
func (b *Binder) validateTarget(target any, names queryNames) (violations []ValidationError, err error) {
	// The validator panics on an unregistered validate tag; turn that into an error. Other panics
	// are re-raised.
	defer func() {
		if p := recover(); p != nil {
			msg, ok := p.(string)
			if !ok || !strings.HasPrefix(msg, undefinedValidationPrefix) {
				panic(p)
			}
			violations, err = nil, fmt.Errorf("reqbind: %s", msg)
		}
	}()
	return validateStruct(b.validate, target, b.detailFunc, names)
}

// validatorFieldName names fields in the validator's error texts: the goReq tag, else the json
// tag, else the Go name.
func validatorFieldName(fld reflect.StructField) string {
	if name := tagName(fld, GoReqTag); name != "" && name != "-" {
		return name
	}
	if name := tagName(fld, JSONTag); name != "-" {
		return name
	}
	return ""
}

// decodeRequest is the decoding half of Bind: it fills target with its defaults, then each
// top-level field from the request part its goReq tag names.
func decodeRequest(r *http.Request, target any, s decodeSettings) ([]ValidationError, queryNames, error) {
	v := reflect.ValueOf(target)

	if v.Kind() != reflect.Ptr || v.Elem().Kind() != reflect.Struct {
		return nil, nil, errors.New("target must be a pointer to a struct")
	}

	v = v.Elem()
	t := v.Type()

	var body []byte
	bodyRead := false
	var violations []ValidationError
	names := queryNames{}

	hasQuery := false
	for i := 0; i < t.NumField(); i++ {
		if goReqName(t.Field(i)) == QueryParamTag {
			if hasQuery {
				return nil, nil, errors.New(`reqbind: target must have at most one goReq:"query" field`)
			}
			hasQuery = true
		}
	}

	if err := applyDefaults(v, target, s.defaults); err != nil {
		return nil, nil, err
	}

	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		sf := t.Field(i)

		var failures []fieldLocation
		var err error
		switch goReqName(sf) {
		case HeaderTag:
			failures, err = decodeHeaders(lowercaseHeaders(r.Header), field)

		case QueryParamTag:
			var queryViolations []ValidationError
			queryViolations, err = decodeQuery(r, field, s, names)
			violations = append(violations, queryViolations...)

		case PathParamTag:
			failures, err = decodePathParams(r.URL, field, s.pathParam, s.urlTemplate)

		case BodyTag:
			if !bodyRead {
				if body, err = readBody(r, s); err != nil {
					return nil, nil, err
				}
				bodyRead = true
			}
			emptyIsZero := s.emptyBodyIsZero || hasTagOption(sf, GoReqTag, "omitempty")
			var bodyViolations []ValidationError
			bodyViolations, err = decodeBody(body, field, emptyIsZero, s)
			violations = append(violations, bodyViolations...)
		}
		if err != nil {
			return nil, nil, err
		}
		for _, loc := range failures {
			violations = append(violations, sourceViolation(loc, typeTag, s.detailFunc))
		}
	}

	// No query field: the query is only checked for unknown keys.
	if !hasQuery && s.disallowUnknownQuery {
		queryViolations, err := decodeQuery(r, reflect.Value{}, s, names)
		if err != nil {
			return nil, nil, err
		}
		violations = append(violations, queryViolations...)
	}

	return violations, names, nil
}

// hasTagOption reports whether a tag has an option, e.g. "omitempty" in goReq:"body,omitempty".
func hasTagOption(sf reflect.StructField, key, option string) bool {
	_, opts, _ := strings.Cut(sf.Tag.Get(key), ",")
	for opts != "" {
		var o string
		o, opts, _ = strings.Cut(opts, ",")
		if o == option {
			return true
		}
	}
	return false
}
