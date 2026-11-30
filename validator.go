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

	"github.com/go-playground/validator/v10"
)

const fieldErrMsg = "Key: '%s' Error:Field validation for '%s' failed on the '%s' tag"

// CustomValidator wraps the go-playground validator with custom validation support.
//
// Deprecated: use New and Bind.
type CustomValidator struct {
	Validator *validator.Validate
}

// NewCustomValidator creates a new CustomValidator and registers the provided custom validation functions.
//
// Deprecated: use New and Bind.
func NewCustomValidator(customValidations map[string]validator.Func) (*CustomValidator, error) {
	b, err := New(Config{CustomValidations: customValidations})
	if err != nil {
		return nil, err
	}

	return &CustomValidator{Validator: b.validate}, nil
}

// ValidationError represents a structured validation error returned by the Validate function.
type ValidationError struct {
	Detail string `json:"detail"`
	Source struct {
		Pointer   string `json:"pointer,omitempty"`
		Parameter string `json:"parameter,omitempty"`
		Header    string `json:"header,omitempty"`
	} `json:"source,omitempty"`

	// Tag is the rule that failed, e.g. "required" or "oneof".
	Tag string `json:"tag,omitempty"`

	// Param is the rule's parameter, e.g. "a b" for "oneof=a b". Empty for rules without one.
	Param string `json:"param,omitempty"`

	// Field is the wire name of the failing field: the json name in the body, the goReq name for
	// path, query and header (an untagged query field uses its Go name with the first letter
	// lower-cased). It is the leaf name only; Source holds the full location. A failing slice
	// element or map key or value is named after the collection holding it.
	Field string `json:"field,omitempty"`
}

// Validate validates the exposed fields of the given struct, including nested structs.
//
// Deprecated: use New and Bind.
func (v *CustomValidator) Validate(input any) ([]ValidationError, error) {
	return validateStruct(v.Validator, input, nil, nil)
}

// validateStruct runs v on input and converts its field errors into ValidationErrors. A nil
// detailFunc keeps the default Detail text. names, which may be nil, renames query locations to
// the keys the client sent.
func validateStruct(v *validator.Validate, input any, detailFunc func(ValidationError) string, names queryNames) ([]ValidationError, error) {
	err := v.Struct(input)
	if err == nil {
		return nil, nil
	}

	var validationErrors []ValidationError
	var vErrors validator.ValidationErrors
	if !errors.As(err, &vErrors) {
		return nil, err
	}

	for _, fieldError := range vErrors {
		ve, e := handleValidationError(input, fieldError, detailFunc, names)
		if e != nil {
			return nil, e
		}
		validationErrors = append(validationErrors, *ve)
	}

	return validationErrors, nil
}

// handleValidationError converts a single field error into a structured ValidationError. The
// source is decided only by the goReq tag of the top-level container the field sits in.
func handleValidationError(input any, fieldError validator.FieldError, detailFunc func(ValidationError) string, names queryNames) (*ValidationError, error) {
	loc, err := locateField(input, fieldError.StructNamespace(), names)
	if err != nil {
		return nil, err
	}

	e := &ValidationError{
		Tag:   fieldError.Tag(),
		Param: fieldError.Param(),
		// From the walker, not fieldError.Field(): the validator's name function cannot see the
		// container, so it misnames untagged query fields.
		Field: loc.field,
	}
	var key string
	switch loc.container {
	case HeaderTag:
		key = loc.parameter()
		e.Source.Header = key
	case PathParamTag, QueryParamTag:
		key = loc.parameter()
		e.Source.Parameter = key
	case BodyTag:
		key = loc.pointer()
		e.Source.Pointer = key
	default:
		key = loc.parameter()
	}
	// The default text is kept byte-identical to earlier releases so existing callers see no change.
	e.Detail = createDetail(fieldError, key)
	if detailFunc != nil {
		e.Detail = detailFunc(*e)
	}

	return e, nil
}

// createDetail formats a validation error detail message from the field error and key.
func createDetail(fe validator.FieldError, key string) string {
	return fmt.Sprintf(fieldErrMsg, key, fe.Field(), fe.Tag())
}
