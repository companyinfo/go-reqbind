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
	"reflect"

	"github.com/go-playground/validator/v10"
)

// Struct tag keys used to identify which part of the HTTP request a field maps to.
const (
	GoReqTag      = "goReq"
	HeaderTag     = "header"
	QueryParamTag = "query"
	PathParamTag  = "path"
	BodyTag       = "body"
	JSONTag       = "json"
)

// Options holds optional configuration for the UnmarshalAndValidate function.
// URLTemplate is needed when you want to extract path parameters.
// CustomValidations is needed when you want to add custom validation functions.
type Options struct {
	URLTemplate       string
	CustomValidations map[string]validator.Func
}

// UnmarshalAndValidate unmarshals the HTTP request into the provided struct and then validates it.
func UnmarshalAndValidate(request http.Request, target any, options *Options) ([]ValidationError, error) {
	// Unmarshal the HTTP request into the target struct.
	var urlTemplate string
	if options != nil {
		urlTemplate = options.URLTemplate
	}
	err := Unmarshal(request, target, urlTemplate)
	if err != nil {
		return nil, err
	}

	// Create a new validator.
	var customValidations map[string]validator.Func
	if options != nil && options.CustomValidations != nil {
		customValidations = options.CustomValidations
	}
	v, err := NewCustomValidator(customValidations)
	if err != nil {
		return nil, err
	}

	// Validate the target struct.
	vErr, err := v.Validate(target)
	if err != nil || vErr != nil {
		return vErr, err
	}

	return nil, nil
}

// Unmarshal parses the HTTP request and stores the result in the value pointed to by the target.
func Unmarshal(request http.Request, target any, urlTemplate string) error {
	v := reflect.ValueOf(target)

	// Ensure the target is a pointer to a struct so it can be modified.
	if v.Kind() != reflect.Ptr || v.Elem().Kind() != reflect.Struct {
		return errors.New("target must be a pointer to a struct")
	}

	v = v.Elem()

	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)

		fieldType := reflect.TypeOf(target).Elem().Field(i)
		tag := fieldType.Tag.Get(GoReqTag)

		switch tag {
		case HeaderTag:
			// Decode the header fields of the target.
			if err := decodeHeaders(lowercaseHeaders(request.Header), field); err != nil {
				return err
			}

		case QueryParamTag:
			// Decode the query parameter fields of the target.
			if err := decodeQueryParams(request.URL.Query(), field); err != nil {
				return err
			}

		case PathParamTag:
			// Decode the path parameter fields of the target.
			if err := decodePathParams(request, field, urlTemplate); err != nil {
				return err
			}

		case BodyTag:
			// Decode the body field of the target.
			if err := decodeBody(request, field); err != nil {
				return err
			}
		}
	}

	return nil
}
