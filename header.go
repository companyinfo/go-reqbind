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
)

// decodeHeaders populates struct fields from HTTP headers. It returns the location of every
// header whose value does not convert to its field's type.
func decodeHeaders(headers http.Header, fieldValues reflect.Value) ([]fieldLocation, error) {
	if fieldValues.Kind() != reflect.Struct {
		return nil, errors.New("decode header: target is not a struct")
	}

	var failures []fieldLocation
	for i := 0; i < fieldValues.NumField(); i++ {
		headerKey := goReqName(fieldValues.Type().Field(i))
		if headerKey == "" || headerKey == "-" {
			continue
		}

		headerValues, ok := headers[strings.ToLower(headerKey)]
		if !ok || len(headerValues) == 0 {
			continue
		}

		field := fieldValues.Field(i)
		if !field.CanSet() {
			continue
		}

		var err error
		if field.Kind() == reflect.Slice && !isTextUnmarshaler(field.Type()) {
			err = setSlice(field, headerValues)
		} else {
			err = setScalar(field, strings.Join(headerValues, ","))
		}
		if errors.Is(err, errInvalidScalar) {
			failures = append(failures, fieldLocation{container: HeaderTag, tokens: []string{headerKey}, field: headerKey})
		} else if err != nil {
			return nil, fmt.Errorf("decode header %s: %w", headerKey, err)
		}
	}

	return failures, nil
}
