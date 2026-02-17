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
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

const fieldErrMsg = "Key: '%s' Error:Field validation for '%s' failed on the '%s' tag"

// CustomValidator wraps the go-playground validator with custom validation support.
type CustomValidator struct {
	Validator *validator.Validate
}

// NewCustomValidator creates a new CustomValidator and registers the provided custom validation functions.
func NewCustomValidator(customValidations map[string]validator.Func) (*CustomValidator, error) {
	v := validator.New(validator.WithRequiredStructEnabled())

	for tag, fn := range customValidations {
		if err := v.RegisterValidation(tag, fn); err != nil {
			return nil, fmt.Errorf("error registering validation '%s': %w", tag, err)
		}
	}

	// Use the goReq tag value instead of the struct field name.
	v.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name := strings.SplitN(fld.Tag.Get(GoReqTag), ",", 2)[0]
		if name == "-" {
			return fld.Name
		}
		return name
	})

	return &CustomValidator{Validator: v}, nil
}

// ValidationError represents a structured validation error returned by the Validate function.
type ValidationError struct {
	Detail string `json:"detail"`
	Source struct {
		Pointer   string `json:"pointer,omitempty"`
		Parameter string `json:"parameter,omitempty"`
		Header    string `json:"header,omitempty"`
	} `json:"source,omitempty"`
}

// Validate validates the exposed fields of the given struct, including nested structs.
func (v *CustomValidator) Validate(input any) ([]ValidationError, error) {
	err := v.Validator.Struct(input)
	if err == nil {
		return nil, nil
	}

	var validationErrors []ValidationError
	var vErrors validator.ValidationErrors
	// Check if the error is of type validator.ValidationErrors.
	if !errors.As(err, &vErrors) {
		return nil, err
	}

	// Iterate over the validation errors.
	for _, fieldError := range vErrors {
		ve, e := handleValidationError(input, fieldError)
		if e != nil {
			return nil, e
		}
		validationErrors = append(validationErrors, *ve)
	}

	return validationErrors, nil
}

// handleValidationError converts a single field error into a structured ValidationError.
func handleValidationError(input any, fieldError validator.FieldError) (*ValidationError, error) {
	e := &ValidationError{}
	nameSpace := fieldError.Namespace()

	// Check if the error is related to headers.
	if strings.Contains(nameSpace, HeaderTag) {
		key, err := transform(input, fieldError.StructNamespace(), GoReqTag)
		if err != nil {
			return nil, err
		}
		e.Source.Header = key
		e.Detail = createDetail(fieldError, key)
	}
	// Check if the error is related to path parameters.
	if strings.Contains(nameSpace, PathParamTag) {
		key, err := transform(input, fieldError.StructNamespace(), GoReqTag)
		if err != nil {
			return nil, err
		}
		e.Source.Parameter = key
		e.Detail = createDetail(fieldError, key)
	}
	// Check if the error is related to query parameters.
	if strings.Contains(nameSpace, QueryParamTag) {
		key := transformQueryParams(fieldError.StructNamespace())
		e.Source.Parameter = key
		e.Detail = createDetail(fieldError, key)
	}
	// Check if the error is related to the request body.
	if strings.Contains(nameSpace, BodyTag) {
		key, err := transform(input, fieldError.StructNamespace(), JSONTag)
		if err != nil {
			return nil, err
		}
		e.Source.Pointer = key
		e.Detail = createDetail(fieldError, key)
	}

	return e, nil
}

// transform converts a struct namespace path into a tag-based path (e.g. JSON pointer or bracket notation).
func transform(input any, structNamespace string, inputTag string) (string, error) {
	// Use reflection to get the type of the input.
	inputType := reflect.TypeOf(input)

	// Split the namespace string by ".".
	parts := strings.Split(structNamespace, ".")

	var tags []string
	for _, part := range parts[1:] {
		if inputType.Kind() == reflect.Ptr || inputType.Kind() == reflect.Slice {
			inputType = inputType.Elem()
		}
		// Handle slice indexing: extract the field name without the index (e.g. fieldName[0] -> fieldName).
		// The index is stored separately to add it to the path correctly.
		index := extractStringBetween(part, "[", "]")
		if index != "" {
			part = part[0 : len(part)-(len(index)+2)] // turn `param[0]` into `param`
		}
		field, found := inputType.FieldByName(part)
		if !found {
			return "", fmt.Errorf("%s field not found", part)
		}
		tag := field.Tag.Get(inputTag)
		tag = strings.ReplaceAll(tag, ",", "")
		tag = strings.ReplaceAll(tag, "omitempty", "")

		// If the tag is not set for a field, use the struct field name.
		if tag == "-" {
			tag = part
		}
		tags = append(tags, tag)
		if index != "" {
			tags = append(tags, index)
		}
		inputType = field.Type
	}

	// Reassemble the tags with slashes for body fields (JSON pointer format).
	if inputTag == JSONTag {
		result := "/" + strings.Join(tags[1:], "/")     // skip the body tag (should be the first one)
		result = strings.Replace(result, "//", "/", -1) // needed for embedded structs
		return result, nil
	}
	result := tags[1]
	// Reassemble the remaining tags with bracket notation.
	for _, tag := range tags[2:] {
		result += "[" + tag + "]"
	}

	return result, nil
}

// transformQueryParams converts a struct namespace into bracket-notation query parameter format.
func transformQueryParams(structNamespace string) string {
	// Split the namespace string by ".".
	parts := strings.Split(structNamespace, ".")

	// Check if there are at least two parts to remove.
	if len(parts) <= 2 {
		return structNamespace
	}
	// Remove the first two parts (root struct and query params field).
	parts = parts[2:]

	result := parts[0]
	// Reassemble the remaining parts with bracket notation.
	for _, part := range parts[1:] {
		result += "[" + part + "]"
	}

	return result
}

// createDetail formats a validation error detail message from the field error and key.
func createDetail(fe validator.FieldError, key string) string {
	return fmt.Sprintf(fieldErrMsg, key, fe.Field(), fe.Tag())
}

// extractStringBetween extracts the substring between the first occurrence of start and end delimiters.
func extractStringBetween(input string, start string, end string) string {
	result := []string{}
	extract := false
	for _, letter := range strings.Split(input, "") {
		if letter == end {
			break
		}
		if extract {
			result = append(result, letter)
		}
		if letter == start {
			extract = true
		}
	}

	return strings.Join(result, "")
}
