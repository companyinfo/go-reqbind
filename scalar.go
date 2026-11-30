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
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"strconv"
)

// errInvalidScalar marks a value the client sent that does not convert to its field's type. Any
// other error from setScalar means the field's type cannot be bound at all.
var errInvalidScalar = errors.New("reqbind: value does not convert to the field type")

var textUnmarshalerType = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()

// setScalar converts raw into field. The field is left untouched when conversion fails.
func setScalar(field reflect.Value, raw string) error {
	t := field.Type()

	// Checked before the kinds: uuid.UUID is an array and time.Time a struct, and a custom enum
	// may be a string or an int whose plain conversion would skip its own checks.
	if isTextUnmarshaler(t) {
		v := reflect.New(t)
		if err := v.Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(raw)); err != nil {
			return fmt.Errorf("%w: %w", errInvalidScalar, err)
		}
		field.Set(v.Elem())
		return nil
	}

	switch t.Kind() {
	case reflect.String:
		field.SetString(raw)
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("%w: %w", errInvalidScalar, err)
		}
		field.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, err := strconv.ParseInt(raw, 10, t.Bits())
		if err != nil {
			return fmt.Errorf("%w: %w", errInvalidScalar, err)
		}
		field.SetInt(i)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u, err := strconv.ParseUint(raw, 10, t.Bits())
		if err != nil {
			return fmt.Errorf("%w: %w", errInvalidScalar, err)
		}
		field.SetUint(u)
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(raw, t.Bits())
		if err != nil {
			return fmt.Errorf("%w: %w", errInvalidScalar, err)
		}
		field.SetFloat(f)
	case reflect.Ptr:
		v := reflect.New(t.Elem())
		if err := setScalar(v.Elem(), raw); err != nil {
			return err
		}
		field.Set(v)
	default:
		return fmt.Errorf("reqbind: cannot bind a value to a field of type %s", t)
	}
	return nil
}

// setSlice converts each of raws into a new element of the slice field. A nil raws sets the field
// to nil. The field is left untouched when any element fails.
func setSlice(field reflect.Value, raws []string) error {
	if raws == nil {
		field.Set(reflect.Zero(field.Type()))
		return nil
	}
	s := reflect.MakeSlice(field.Type(), len(raws), len(raws))
	for i, raw := range raws {
		if err := setScalar(s.Index(i), raw); err != nil {
			return err
		}
	}
	field.Set(s)
	return nil
}

func isTextUnmarshaler(t reflect.Type) bool {
	return reflect.PointerTo(t).Implements(textUnmarshalerType)
}

// sourceViolation reports a client mistake in a path, query or header value: a value setScalar
// rejected (Tag "type"), or a query key that is unknown or malformed.
func sourceViolation(loc fieldLocation, tag string, detailFunc func(ValidationError) string) ValidationError {
	e := ValidationError{Tag: tag, Field: loc.field}
	key := loc.parameter()
	if loc.container == HeaderTag {
		e.Source.Header = key
	} else {
		e.Source.Parameter = key
	}
	e.Detail = fmt.Sprintf(fieldErrMsg, key, e.Field, tag)
	if detailFunc != nil {
		e.Detail = detailFunc(e)
	}
	return e
}
