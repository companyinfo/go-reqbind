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

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"

	"go.companyinfo.dev/go-reqbind"
)

// AuthenticatedRequest demonstrates header extraction and validation.
type AuthenticatedRequest struct {
	Header struct {
		Authorization  string   `goReq:"Authorization" validate:"required"`
		ClientID       string   `goReq:"X-Client-Id" validate:"required"`
		ContentType    string   `goReq:"Content-Type"`
		AcceptEncoding []string `goReq:"Accept-Encoding"`
		UserAgent      string   `goReq:"User-Agent"`
	} `goReq:"header"`
}

func main() {
	// Simulate a request with various headers.
	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Set("Authorization", "Bearer token123")
	req.Header.Set("X-Client-Id", "client-456")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Add("Accept-Encoding", "gzip")
	req.Header.Add("Accept-Encoding", "deflate")
	req.Header.Add("Accept-Encoding", "br")
	req.Header.Set("User-Agent", "MyApp/1.0")

	// Build the binder once (e.g. at startup) and reuse it for every request.
	binder, err := reqbind.New(reqbind.Config{})
	if err != nil {
		log.Fatalf("Error building binder: %v", err)
	}

	// Bind and validate.
	request := &AuthenticatedRequest{}
	validationErrors, err := binder.Bind(req, request, nil)
	if err != nil {
		log.Fatalf("Error binding request: %v", err)
	}

	if validationErrors != nil {
		fmt.Println("Validation errors:")
		if err := json.NewEncoder(log.Writer()).Encode(validationErrors); err != nil {
			log.Fatalf("Error encoding validation errors: %v", err)
		}
		return
	}

	// Use the unmarshaled headers.
	fmt.Printf("Authorization: %s\n", request.Header.Authorization)
	fmt.Printf("Client ID: %s\n", request.Header.ClientID)
	fmt.Printf("Content Type: %s\n", request.Header.ContentType)
	fmt.Printf("Accept Encoding: %v\n", request.Header.AcceptEncoding)
	fmt.Printf("User Agent: %s\n", request.Header.UserAgent)

	// Output:
	// Authorization: Bearer token123
	// Client ID: client-456
	// Content Type: application/json
	// Accept Encoding: [gzip deflate br]
	// User Agent: MyApp/1.0
}
