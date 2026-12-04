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
	"strings"

	"go.companyinfo.dev/go-reqbind"
)

// SimpleCreateUserRequest demonstrates a basic POST request with body validation.
type SimpleCreateUserRequest struct {
	Body struct {
		Username string `json:"username" validate:"required,min=3,max=20"`
		Email    string `json:"email" validate:"required,email"`
		Age      int    `json:"age" validate:"required,min=18,max=120"`
	} `goReq:"body"`
}

func main() {
	// Simulate a POST request.
	body := `{
		"username": "johndoe",
		"email": "john@example.com",
		"age": 25
	}`

	req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	// Build the binder once (e.g. at startup) and reuse it for every request.
	binder, err := reqbind.New(reqbind.Config{})
	if err != nil {
		log.Fatalf("Error building binder: %v", err)
	}

	// Bind and validate.
	request := &SimpleCreateUserRequest{}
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

	// Use the unmarshaled data.
	fmt.Printf("User created: %s (%s), Age: %d\n",
		request.Body.Username,
		request.Body.Email,
		request.Body.Age)

	// Output:
	// User created: johndoe (john@example.com), Age: 25
}
