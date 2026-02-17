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
	"strconv"
	"strings"
)

// decodeHeaders populates struct fields from HTTP headers using reflection.
func decodeHeaders(headers http.Header, target any) error {
	fieldValues := target.(reflect.Value)

	if fieldValues.Kind() != reflect.Struct {
		return errors.New("decode header: target is not a struct")
	}

	// Iterate over the struct fields.
	for i := 0; i < fieldValues.NumField(); i++ {

		headerKey := fieldValues.Type().Field(i).Tag.Get(GoReqTag)

		if headerKey == "" || headerKey == "-" {
			continue
		}

		headerValues, ok := headers[strings.ToLower(headerKey)]
		if !ok || len(headerValues) == 0 {
			continue
		}

		field := fieldValues.Field(i)
		if !field.IsValid() || !field.CanSet() {
			continue
		}

		switch field.Kind() {
		case reflect.String:
			field.SetString(strings.Join(headerValues, ",")) // Join the values if multiple
		case reflect.Int:
			if intValue, err := strconv.Atoi(headerValues[0]); err == nil {
				field.SetInt(int64(intValue))
			}
		case reflect.Slice:
			field.Set(reflect.ValueOf(headerValues))
		default:
			return fmt.Errorf("unsupported kind %s", field.Kind())
		}
	}

	return nil
}
