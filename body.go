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
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
)

// decodeBody populates struct fields from the HTTP request body using JSON unmarshal.
func decodeBody(request http.Request, target any) error {
	field := target.(reflect.Value)

	if field.Kind() != reflect.Struct {
		return errors.New("decode body: target is not a struct")
	}

	body, err := io.ReadAll(request.Body)
	if err != nil {
		return err
	}

	temp := reflect.New(field.Type()).Interface()

	if err = json.Unmarshal(body, &temp); err != nil {
		return err
	}

	field.Set(reflect.ValueOf(temp).Elem())

	return nil
}
