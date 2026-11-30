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
	"net/url"
	"reflect"
	"strings"
)

// decodePathParams populates struct fields from the path parameters, read through pathParam when
// it is set and otherwise from the path of u matched against urlTemplate. It returns the location
// of every parameter whose value does not convert to its field's type.
func decodePathParams(u *url.URL, fieldValues reflect.Value, pathParam func(string) string, urlTemplate string) ([]fieldLocation, error) {
	if fieldValues.Kind() != reflect.Struct {
		return nil, fmt.Errorf("decode path params: target is not a struct")
	}

	lookup, err := pathLookup(u, pathParam, urlTemplate)
	if err != nil {
		return nil, err
	}

	var failures []fieldLocation
	for i := 0; i < fieldValues.NumField(); i++ {
		pathParamName := goReqName(fieldValues.Type().Field(i))
		if pathParamName == "" || pathParamName == "-" {
			continue
		}

		field := fieldValues.Field(i)
		if !field.CanSet() {
			continue
		}

		// The client cannot leave a parameter out of a route that matched, so a missing one
		// means the route and the struct disagree. An empty value counts as missing because
		// gin's Param cannot tell the two apart.
		pathParamValue := lookup(pathParamName)
		if pathParamValue == "" {
			return nil, fmt.Errorf("decode path params: route does not supply path parameter %q", pathParamName)
		}

		err := setScalar(field, pathParamValue)
		if errors.Is(err, errInvalidScalar) {
			failures = append(failures, fieldLocation{container: PathParamTag, tokens: []string{pathParamName}, field: pathParamName})
		} else if err != nil {
			return nil, fmt.Errorf("decode path params: %s: %w", pathParamName, err)
		}
	}

	return failures, nil
}

// pathLookup returns the source of path parameter values: pathParam when set, otherwise the
// parameters urlTemplate extracts from the path of u.
func pathLookup(u *url.URL, pathParam func(string) string, urlTemplate string) (func(string) string, error) {
	if pathParam != nil {
		return pathParam, nil
	}

	if urlTemplate == "" {
		return nil, fmt.Errorf("decode path params: neither PathParam nor URLTemplate is set")
	}

	if u == nil {
		return nil, fmt.Errorf("decode path params: request has no URL")
	}

	params, err := extractParams(u.Path, urlTemplate)
	if err != nil {
		return nil, err
	}
	return func(name string) string { return params[name] }, nil
}

// extractParams extracts the parameters based on the given URL pattern.
func extractParams(url, template string) (map[string]string, error) {
	urlParts := strings.Split(url, "/")
	templateParts := strings.Split(template, "/")

	if len(urlParts) < len(templateParts) {
		return nil, fmt.Errorf("decode path params: invalid url path")
	}
	params := make(map[string]string)

	for i, templatePart := range templateParts {
		if strings.HasPrefix(templatePart, ":") {
			paramName := templatePart[1:]
			if paramName == "" {
				return nil, fmt.Errorf("decode path params:: invalid url template")
			}
			params[paramName] = urlParts[i]
		} else if templatePart != urlParts[i] {
			return nil, fmt.Errorf("decode path params: invalid url path")
		}
	}

	return params, nil
}
