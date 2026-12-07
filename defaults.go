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
	"slices"
	"sync"
)

// DefaultTag gives a header, query or body field the value it gets when the request leaves it
// out. For example:
//
//	Limit int      `goReq:"limit" default:"20"`
//	Sort  []string `goReq:"sort" default:"-created,name"`
const DefaultTag = "default"

// TypeDefaults is one entry of Config.Defaults: the defaults a Binder uses for one request
// struct. Build it with DefaultsFor.
type TypeDefaults struct {
	typ reflect.Type
	set func(any)
}

// DefaultsFor lets a deployment choose the defaults of one request struct, for example a page size
// read from its settings. The values it sets replace the default tags, and the request still
// replaces both:
//
//	reqbind.New(reqbind.Config{Defaults: []reqbind.TypeDefaults{
//		reqbind.DefaultsFor(func(r *ListUsersRequest) { r.Query.Limit = settings.PageSize }),
//	}})
//
// set runs for every request, and the request is decoded into what it sets. Assign new slices and
// maps (e.g. with slices.Clone), never ones shared between requests.
func DefaultsFor[T any](set func(*T)) TypeDefaults {
	d := TypeDefaults{typ: reflect.TypeFor[T]()}
	if set != nil {
		d.set = func(target any) { set(target.(*T)) }
	}
	return d
}

// typeDefaults is used by New to look up Config.Defaults by request struct when binding.
func typeDefaults(defaults []TypeDefaults) (map[reflect.Type]func(any), error) {
	byType := make(map[reflect.Type]func(any), len(defaults))
	for _, d := range defaults {
		if d.set == nil {
			return nil, errors.New("reqbind: Config.Defaults entries must be built with DefaultsFor and a non-nil function")
		}
		byType[d.typ] = d.set
	}
	return byType, nil
}

// defaultField is one default tag, ready to be copied into a request struct. For Query.Limit in
//
//	type ListUsersRequest struct {
//		Header struct{ ... } `goReq:"header"`
//		Query  struct {
//			Sort  string
//			Limit int `default:"20"`
//		} `goReq:"query"`
//	}
//
// index is [1 1] (the second field, then its second field) and value is the int 20.
type defaultField struct {
	index []int
	value reflect.Value
}

// defaultPlan holds every default tag of one request struct, or the reason its tags are invalid.
type defaultPlan struct {
	fields []defaultField
	err    error
}

// defaultPlans remembers the defaultPlan of every request struct Bind has seen, so the tags are
// read and converted once per struct instead of once per request.
var defaultPlans sync.Map

// applyDefaults is the first step of decoding a request: it fills the request struct with its tag
// defaults, then with the Binder's configured defaults. The request values decoded afterwards
// replace them, which gives the order request > configured > tag.
func applyDefaults(v reflect.Value, target any, configured map[reflect.Type]func(any)) error {
	plan := tagDefaults(v.Type())
	if plan.err != nil {
		return plan.err
	}
	for _, f := range plan.fields {
		// Walk to the field; a nil pointer body container is allocated on the way.
		field := v
		for _, i := range f.index {
			var err error
			if field, err = allocPointers(field); err != nil {
				return err
			}
			field = field.Field(i)
		}
		field.Set(cloneSlice(f.value))
	}
	if set := configured[v.Type()]; set != nil {
		set(target)
	}
	return nil
}

// tagDefaults returns the default plan of request struct t, reading its tags on first use.
func tagDefaults(t reflect.Type) defaultPlan {
	if plan, ok := defaultPlans.Load(t); ok {
		return plan.(defaultPlan)
	}
	fields, err := buildDefaultPlan(t)
	plan := defaultPlan{fields: fields, err: err}
	defaultPlans.Store(t, plan)
	return plan
}

// buildDefaultPlan reads every default tag of request struct t and rejects the ones that could
// never apply. Defaults are only allowed inside header, query and body parts:
//
//	Header struct{ Lang string `default:"nl"` } `goReq:"header"` // allowed
//	Path   struct{ ID   int    `default:"1"` }  `goReq:"path"`   // error: a path parameter is never absent
//	Query  struct{ Page int }  `goReq:"query" default:"1"`        // error: belongs on Page, not on Query
func buildDefaultPlan(t reflect.Type) ([]defaultField, error) {
	var plan []defaultField
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		name := t.Name() + "." + sf.Name
		if _, ok := sf.Tag.Lookup(DefaultTag); ok {
			return nil, fmt.Errorf("reqbind: %s: a default tag belongs on a field inside a header, query or body part", name)
		}

		container := goReqName(sf)
		fields, err := collectDefaults(sf.Type, []int{i}, name, container == BodyTag, map[reflect.Type]bool{})
		if err != nil {
			return nil, err
		}
		if len(fields) == 0 {
			continue
		}
		switch container {
		case HeaderTag, QueryParamTag, BodyTag:
			plan = append(plan, fields...)
		case PathParamTag:
			return nil, fmt.Errorf("reqbind: %s: path parameters cannot have defaults; a missing path parameter is a route error", name)
		default:
			return nil, fmt.Errorf("reqbind: %s: a default tag belongs on a field inside a header, query or body part", name)
		}
	}
	return plan, nil
}

// collectDefaults is used by buildDefaultPlan to find the default tags inside one request part,
// including nested structs such as filter[status]. index and name say where t sits in the request
// struct, e.g. [2 0] and "ListUsersRequest.Query.Filter", for the errors and the plan.
//
// A struct behind a pointer cannot hold defaults, because filling them would make the pointer
// non-nil. The body part itself is the exception (ptrOK), since it is always set:
//
//	Body   *Payload `goReq:"body"`                           // allowed, Payload may hold defaults
//	Filter *struct{ Status string `default:"active"` }       // error inside a query part
func collectDefaults(t reflect.Type, index []int, name string, ptrOK bool, seen map[reflect.Type]bool) ([]defaultField, error) {
	st := derefType(t)
	if st.Kind() != reflect.Struct || isTextUnmarshaler(st) || seen[st] {
		return nil, nil
	}
	seen[st] = true
	defer delete(seen, st)

	var fields []defaultField
	for i := 0; i < st.NumField(); i++ {
		sf := st.Field(i)
		fieldIndex := append(slices.Clone(index), i)
		fieldName := name + "." + sf.Name

		var found []defaultField
		var err error
		raw, tagged := sf.Tag.Lookup(DefaultTag)
		if tagged {
			var f defaultField
			f, err = newDefaultField(sf, fieldIndex, fieldName, raw)
			found = []defaultField{f}
		} else {
			found, err = collectNestedDefaults(sf.Type, fieldIndex, fieldName, seen)
		}
		if err != nil {
			return nil, err
		}
		// An unexported field cannot be set, but an embedded unexported struct's exported fields can:
		//
		//	type paging struct{ Limit int `default:"20"` }
		//	Query struct{ paging } `goReq:"query"` // allowed, sets Query.Limit
		if len(found) > 0 && !sf.IsExported() && (tagged || !sf.Anonymous) {
			return nil, fmt.Errorf("reqbind: %s: an unexported field cannot have defaults", fieldName)
		}
		fields = append(fields, found...)
	}

	if len(fields) > 0 && t.Kind() == reflect.Ptr && !ptrOK {
		return nil, fmt.Errorf("reqbind: %s: defaults cannot sit behind a pointer, as applying them would make it non-nil", name)
	}
	return fields, nil
}

// collectNestedDefaults is used by collectDefaults for a field without a default tag of its own,
// to find the tags further down. Tags inside slice, array or map elements are an error, because
// the elements only exist once the request is decoded:
//
//	Items []struct{ Qty int `json:"qty" default:"1"` } `json:"items"` // error
func collectNestedDefaults(t reflect.Type, index []int, name string, seen map[reflect.Type]bool) ([]defaultField, error) {
	switch t.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		inElem, err := collectDefaults(t.Elem(), nil, name+"[]", true, seen)
		if err != nil {
			return nil, err
		}
		if len(inElem) > 0 {
			return nil, fmt.Errorf("reqbind: %s: defaults inside %s elements cannot be applied", name, t.Kind())
		}
		return nil, nil
	default:
		return collectDefaults(t, index, name, false, seen)
	}
}

// newDefaultField converts one default tag when its request struct is first bound, so a mistake
// such as default:"abc" on an int fails right away. It converts like a request value would, so
// default:"2026-01-02T00:00:00Z" works on a time.Time and default:"a,b" on a []string.
func newDefaultField(sf reflect.StructField, index []int, name, raw string) (defaultField, error) {
	t := sf.Type
	if t.Kind() == reflect.Ptr {
		return defaultField{}, fmt.Errorf("reqbind: %s: a pointer field cannot have a default; a pointer tells an absent value from a set one, which a default removes", name)
	}

	value := reflect.New(t).Elem()
	var err error
	if t.Kind() == reflect.Slice && !isTextUnmarshaler(t) {
		err = setSlice(value, splitValues(raw))
	} else {
		err = setScalar(value, raw)
	}
	if err != nil {
		return defaultField{}, fmt.Errorf("reqbind: %s: default %q: %w", name, raw, err)
	}
	return defaultField{index: index, value: value}, nil
}

// cloneSlice gives every request its own copy of a slice default. The plan's value is shared by all
// requests, and decoding a body into the slice would otherwise overwrite it for the next one.
func cloneSlice(v reflect.Value) reflect.Value {
	if v.Kind() != reflect.Slice || v.IsNil() {
		return v
	}
	c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
	reflect.Copy(c, v)
	return c
}
