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

// GetUserProfileRequest demonstrates path parameter extraction.
type GetUserProfileRequest struct {
	PathParams struct {
		UserID string `goReq:"userID" validate:"required"`
		Year   string `goReq:"year" validate:"required"`
	} `goReq:"path"`
}

func main() {
	// Simulate a GET request with path parameters.
	// URL: /api/users/6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91/profile/2024
	req := httptest.NewRequest(
		http.MethodGet,
		"/api/users/6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91/profile/2024",
		nil)

	// Define the URL template to extract path parameters.
	urlTemplate := "/api/users/:userID/profile/:year"

	options := &reqbind.BindOptions{
		URLTemplate: urlTemplate,
	}

	// Build the binder once (e.g. at startup) and reuse it for every request.
	binder, err := reqbind.New(reqbind.Config{})
	if err != nil {
		log.Fatalf("Error building binder: %v", err)
	}

	// Bind and validate.
	request := &GetUserProfileRequest{}
	validationErrors, err := binder.Bind(req, request, options)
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

	// Use the extracted path parameters.
	fmt.Printf("User ID: %s\n", request.PathParams.UserID)
	fmt.Printf("Year: %s\n", request.PathParams.Year)

	// Output:
	// User ID: 6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91
	// Year: 2024
}
