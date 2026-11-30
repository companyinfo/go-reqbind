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

// CreateUserProfileRequest demonstrates complex nested JSON body parsing.
type CreateUserProfileRequest struct {
	Body struct {
		FirstName string `json:"firstName" validate:"required,min=2"`
		LastName  string `json:"lastName" validate:"required,min=2"`
		Email     string `json:"email" validate:"required,email"`
		Phone     string `json:"phone,omitempty"`
		Address   struct {
			Street     string `json:"street,omitempty"`
			City       string `json:"city,omitempty"`
			PostalCode string `json:"postcode,omitempty" validate:"omitempty,len=5"`
			Country    string `json:"country,omitempty"`
		} `json:"address,omitempty"`
		Preferences struct {
			Language string `json:"language,omitempty" validate:"omitempty,oneof=en es fr de"`
			Theme    string `json:"theme,omitempty" validate:"omitempty,oneof=light dark"`
		} `json:"preferences,omitempty"`
	} `goReq:"body"`
}

func main() {
	// Simulate a POST request with a JSON body.
	body := `{
		"firstName": "John",
		"lastName": "Doe",
		"email": "john.doe@example.com",
		"phone": "+1234567890",
		"address": {
			"street": "123 Main St",
			"city": "New York",
			"postcode": "10001",
			"country": "USA"
		},
		"preferences": {
			"language": "en",
			"theme": "dark"
		}
	}`

	req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	// Build the binder once (e.g. at startup) and reuse it for every request.
	binder, err := reqbind.New(reqbind.Config{})
	if err != nil {
		log.Fatalf("Error building binder: %v", err)
	}

	// Bind and validate.
	request := &CreateUserProfileRequest{}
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

	// Use the unmarshaled body data.
	fmt.Printf("Name: %s %s\n", request.Body.FirstName, request.Body.LastName)
	fmt.Printf("Email: %s\n", request.Body.Email)
	fmt.Printf("Phone: %s\n", request.Body.Phone)
	fmt.Printf("Address: %s, %s, %s, %s\n",
		request.Body.Address.Street,
		request.Body.Address.City,
		request.Body.Address.PostalCode,
		request.Body.Address.Country)
	fmt.Printf("Preferences: Language=%s, Theme=%s\n",
		request.Body.Preferences.Language,
		request.Body.Preferences.Theme)

	// Output:
	// Name: John Doe
	// Email: john.doe@example.com
	// Phone: +1234567890
	// Address: 123 Main St, New York, 10001, USA
	// Preferences: Language=en, Theme=dark
}
