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
//
// Deprecated: use Config with New, and BindOptions with Bind.
type Options struct {
	URLTemplate       string
	CustomValidations map[string]validator.Func
}

// UnmarshalAndValidate unmarshals the HTTP request into the provided struct and then validates it.
// It builds a new validator on every call.
//
// Deprecated: use New and Bind.
func UnmarshalAndValidate(request http.Request, target any, options *Options) ([]ValidationError, error) {
	var cfg Config
	var opts BindOptions
	if options != nil {
		cfg.CustomValidations = options.CustomValidations
		opts.URLTemplate = options.URLTemplate
	}

	b, err := New(cfg)
	if err != nil {
		return nil, err
	}

	return b.Bind(&request, target, &opts)
}

// Unmarshal parses the HTTP request and stores the result in the value pointed to by the target.
// It does not validate. A body member of the wrong JSON type is returned as an error carrying the
// violation's Detail.
//
// Deprecated: use New and Bind.
func Unmarshal(request http.Request, target any, urlTemplate string) error {
	violations, _, err := decodeRequest(&request, target, decodeSettings{urlTemplate: urlTemplate})
	if err != nil {
		return err
	}
	if len(violations) > 0 {
		return errors.New(violations[0].Detail)
	}
	return nil
}
