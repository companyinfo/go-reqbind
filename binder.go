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

	// MaxBodyBytes caps the request body. A larger body makes Bind return ErrBodyTooLarge. Zero
	// means no limit.
	MaxBodyBytes int64

	// DisallowUnknownFields makes a body member that no field accepts a violation with Tag
	// "unknown", instead of being ignored.
	DisallowUnknownFields bool
}

// BindOptions holds per-request settings for Bind. A nil *BindOptions means all defaults.
type BindOptions struct {
	// PathParam returns the value of the named path parameter, e.g. gin's ctx.Param. It takes
	// precedence over URLTemplate. An empty result means the route does not supply the
	// parameter, which makes Bind fail with a server error, so an empty segment cannot be bound.
	PathParam func(name string) string

	// URLTemplate is the route template (e.g. "/users/:id") used to extract path parameters
	// from r.URL.Path when PathParam is nil. A parameter the template does not name, an empty
	// segment, or a path that does not match the template makes Bind fail with a server error.
	URLTemplate string

	// RestoreBody puts the bytes Bind read back on r.Body, so a later reader still sees them.
	RestoreBody bool

	// EmptyBodyIsZero binds an empty body as the zero value and still validates it, instead of
	// returning ErrEmptyBody. A body container tagged goReq:"body,omitempty" always behaves so.
	EmptyBodyIsZero bool

	// DisallowUnknownQuery makes a query key that no query field accepts a violation with Tag
	// "unknown" and the key as sent in Source.Parameter, instead of being ignored. A key is
	// unknown when it names no field, puts an inner key on a value that has none, addresses a
	// struct or a map rather than a value inside it, or names a field tagged goReq:"-". A
	// malformed key (an empty or unbalanced bracket) is always a violation, with Tag "malformed".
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
}

// Binder decodes HTTP requests into structs and validates them. Build one with New and reuse it:
// it is safe for concurrent use.
type Binder struct {
	// The validator caches struct metadata per type, so building it once per process is the point.
	validate              *validator.Validate
	detailFunc            func(ValidationError) string
	maxBodyBytes          int64
	disallowUnknownFields bool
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

	return &Binder{
		validate:              v,
		detailFunc:            cfg.DetailFunc,
		maxBodyBytes:          cfg.MaxBodyBytes,
		disallowUnknownFields: cfg.DisallowUnknownFields,
	}, nil
}

// Bind decodes r into target, which must be a pointer to a struct, and validates the result.
//
// Client mistakes are returned as violations with a nil error: rule failures; a path, query or
// header value that does not convert to its field's type; a malformed query key or (with
// DisallowUnknownQuery) an unknown one; and a body member of the wrong JSON type or (with
// DisallowUnknownFields) an unknown one. A query violation names the key as the client sent it. Every conversion failure is reported, but
// encoding/json stops at the first bad member, so a body yields at most one. Rules are not run
// while any conversion failure exists. ErrEmptyBody, ErrInvalidJSON and ErrBodyTooLarge mean the
// body is unreadable. Any other error is a server fault: the target is unusable (including a
// validate tag that was never registered), or the route does not supply a path parameter the
// target declares.
func (b *Binder) Bind(r *http.Request, target any, opts *BindOptions) ([]ValidationError, error) {
	if r == nil {
		return nil, errors.New("request must not be nil")
	}

	s := decodeSettings{
		maxBodyBytes:          b.maxBodyBytes,
		disallowUnknownFields: b.disallowUnknownFields,
		detailFunc:            b.detailFunc,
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

// undefinedValidationPrefix starts the message go-playground/validator panics with when a struct
// uses a validate tag that was never registered.
const undefinedValidationPrefix = "Undefined validation function"

// validateTarget runs the binder's validator on target.
func (b *Binder) validateTarget(target any, names queryNames) (violations []ValidationError, err error) {
	// The validator panics on a validate tag it does not know and offers no way to check a
	// struct's tags beforehand. That is a mistake in the target type, so it is turned into a
	// server-fault error; any other panic is not ours to interpret and is raised again as is.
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
// The body is read at most once, however many body containers there are, and the query string is
// decoded once, against all query containers together, where the first of them sits. Client
// mistakes are collected across all containers; any other error stops decoding. The returned
// queryNames hold the query keys as the client sent them.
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

	var queries []queryContainer
	for i := 0; i < v.NumField(); i++ {
		if goReqName(t.Field(i)) == QueryParamTag {
			queries = append(queries, queryContainer{name: t.Field(i).Name, value: v.Field(i)})
		}
	}
	queryDecoded := false
	decodeQuery := func() error {
		queryDecoded = true
		// A request without a URL, e.g. one built by hand, has no query values to bind.
		if r.URL == nil {
			return nil
		}
		queryViolations, err := decodeQueryParams(r.URL.Query(), queries, s, names)
		violations = append(violations, queryViolations...)
		return err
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
			if !queryDecoded {
				err = decodeQuery()
			}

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

	// Without a query container the query is only looked at to report unknown keys on request.
	if !queryDecoded && s.disallowUnknownQuery {
		if err := decodeQuery(); err != nil {
			return nil, nil, err
		}
	}

	return violations, names, nil
}

// hasTagOption reports whether the tag under key lists option after its name.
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
