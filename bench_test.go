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

package reqbind_test

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"testing"

	reqbind "go.companyinfo.dev/go-reqbind"
)

type benchItem struct {
	Name     string `json:"name" validate:"required,max=32"`
	Quantity int    `json:"quantity" validate:"gte=1,lte=100"`
}

type benchRequest struct {
	Header struct {
		UserID string `goReq:"X-User-Id" validate:"required"`
	} `goReq:"header"`
	Path struct {
		OrderID int `goReq:"orderId" validate:"gte=1"`
	} `goReq:"path"`
	Query struct {
		Page struct {
			Number int `goReq:"number" validate:"gte=1"`
			Size   int `goReq:"size" validate:"gte=1,lte=50"`
		} `goReq:"page"`
		Filter struct {
			Status string `goReq:"status" validate:"omitempty,oneof=open closed"`
		} `goReq:"filter"`
	} `goReq:"query"`
	Body struct {
		Reference string      `json:"reference" validate:"required"`
		Items     []benchItem `json:"items" validate:"required,min=1,dive"`
	} `goReq:"body"`
}

const (
	benchTemplate = "/orders/:orderId"

	validQuery = "page[number]=2&page[size]=20&filter[status]=open"
	validBody  = `{"reference":"ref-1","items":[` +
		`{"name":"apple","quantity":3},{"name":"pear","quantity":1},{"name":"plum","quantity":10}]}`

	// Four rule failures: page size, filter status, an item without a name and one with
	// quantity 0. All values convert, so the rules do run.
	invalidQuery = "page[number]=2&page[size]=500&filter[status]=lost"
	invalidBody  = `{"reference":"ref-1","items":[` +
		`{"name":"","quantity":3},{"name":"pear","quantity":0},{"name":"plum","quantity":10}]}`
	invalidRules = 4
)

// benchCase holds one request whose body is rewound before every iteration, so the loop measures
// binding rather than building requests.
type benchCase struct {
	r      *http.Request
	body   []byte
	reader *bytes.Reader
}

func newBenchCase(b *testing.B, query, body string) *benchCase {
	b.Helper()
	u, err := url.Parse("/orders/42?" + query)
	if err != nil {
		b.Fatal(err)
	}
	c := &benchCase{body: []byte(body), reader: bytes.NewReader(nil)}
	c.r = &http.Request{Method: http.MethodPost, URL: u, Header: http.Header{}}
	c.r.Header.Set("X-User-Id", "user-1")
	c.r.Header.Set("Content-Type", "application/json")
	return c
}

func (c *benchCase) rewind() *http.Request {
	c.reader.Reset(c.body)
	c.r.Body = io.NopCloser(c.reader)
	return c.r
}

func benchmarkBind(b *testing.B, query, body string, wantViolations int) {
	binder, err := reqbind.New(reqbind.Config{})
	if err != nil {
		b.Fatal(err)
	}
	c := newBenchCase(b, query, body)
	opts := &reqbind.BindOptions{URLTemplate: benchTemplate}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ve, err := binder.Bind(c.rewind(), &benchRequest{}, opts)
		if err != nil || len(ve) != wantViolations {
			b.Fatalf("got %d violations and error %v, want %d violations", len(ve), err, wantViolations)
		}
	}
}

func benchmarkUnmarshalAndValidate(b *testing.B, query, body string, wantViolations int) {
	c := newBenchCase(b, query, body)
	opts := &reqbind.Options{URLTemplate: benchTemplate}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ve, err := reqbind.UnmarshalAndValidate(*c.rewind(), &benchRequest{}, opts)
		if err != nil || len(ve) != wantViolations {
			b.Fatalf("got %d violations and error %v, want %d violations", len(ve), err, wantViolations)
		}
	}
}

func BenchmarkBind_Valid(b *testing.B) {
	benchmarkBind(b, validQuery, validBody, 0)
}

func BenchmarkBind_RuleFailures(b *testing.B) {
	benchmarkBind(b, invalidQuery, invalidBody, invalidRules)
}

func BenchmarkUnmarshalAndValidate_Valid(b *testing.B) {
	benchmarkUnmarshalAndValidate(b, validQuery, validBody, 0)
}

func BenchmarkUnmarshalAndValidate_RuleFailures(b *testing.B) {
	benchmarkUnmarshalAndValidate(b, invalidQuery, invalidBody, invalidRules)
}
