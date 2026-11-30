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

// CompleteRequest demonstrates using all request parts together:
// headers, path parameters, query parameters, and body.
type CompleteRequest struct {
	Header struct {
		UserID         string   `goReq:"X-User-Id" validate:"required"`
		ContentType    string   `goReq:"Content-Type"`
		AcceptEncoding []string `goReq:"Accept-Encoding"`
	} `goReq:"header"`

	PathParams struct {
		UserID string `goReq:"userID" validate:"required"`
	} `goReq:"path"`

	QueryParams struct {
		Filter struct {
			User struct {
				Name    string `validate:"required"`
				Profile struct {
					FirstName string `validate:"required,min=2,max=50"`
					LastName  string `validate:"required,min=2,max=50"`
					Email     string `validate:"required,email"`
					Age       uint8  `validate:"required,numeric,gte=18,lte=120"`
					Gender    string `validate:"omitempty,oneof=male female prefer_not_to"`
				}
				Address struct {
					Postcode string `validate:"omitempty,len=5"`
				}
			}
		}
		Page struct {
			Size   int `validate:"min=1,max=100"`
			Number int `validate:"min=1"`
		}
	} `goReq:"query"`

	Body struct {
		Bio string `json:"bio,omitempty"`
	} `goReq:"body"`
}

func main() {
	// Simulate a complete request with all parts.
	url := "/api/users/6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91?" +
		"page[size]=20&page[number]=1&" +
		"filter[user][name]=John%20Doe&" +
		"filter[user][profile][firstName]=John&" +
		"filter[user][profile][lastName]=Doe&" +
		"filter[user][profile][email]=john@example.com&" +
		"filter[user][profile][age]=30&" +
		"filter[user][profile][gender]=male&" +
		"filter[user][address][postcode]=12345"

	body := `{"bio": "Software developer passionate about Go programming"}`
	req := httptest.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-Id", "user-123")
	req.Header.Add("Accept-Encoding", "gzip")
	req.Header.Add("Accept-Encoding", "deflate")

	// Define URL template for path parameters.
	urlTemplate := "/api/users/:userID"

	options := &reqbind.BindOptions{
		URLTemplate: urlTemplate,
	}

	// Build the binder once (e.g. at startup) and reuse it for every request.
	binder, err := reqbind.New(reqbind.Config{})
	if err != nil {
		log.Fatalf("Error building binder: %v", err)
	}

	// Bind and validate.
	request := &CompleteRequest{}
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

	// Use all the unmarshaled data.
	fmt.Println("=== Request Data ===")
	fmt.Println("Header:")
	fmt.Printf("User ID: %s\n", request.Header.UserID)
	fmt.Printf("Content Type: %s\n", request.Header.ContentType)
	fmt.Printf("Accept Encoding: %v\n", request.Header.AcceptEncoding)
	fmt.Println("Path Parameter:")
	fmt.Printf("  User ID: %s\n", request.PathParams.UserID)
	fmt.Println("Query Parameters:")
	fmt.Printf("  User Name: %s\n", request.QueryParams.Filter.User.Name)
	fmt.Printf("  Profile: %s %s (%s), Age: %d, Gender: %s\n",
		request.QueryParams.Filter.User.Profile.FirstName,
		request.QueryParams.Filter.User.Profile.LastName,
		request.QueryParams.Filter.User.Profile.Email,
		request.QueryParams.Filter.User.Profile.Age,
		request.QueryParams.Filter.User.Profile.Gender)
	fmt.Printf("  Postal Code: %s\n", request.QueryParams.Filter.User.Address.Postcode)
	fmt.Printf("  Page: %d/%d\n", request.QueryParams.Page.Number, request.QueryParams.Page.Size)
	fmt.Printf("\nBody:\n")
	fmt.Printf("  Bio: %s\n", request.Body.Bio)

	// Output:
	// === Request Data ===
	// Header:
	// User ID: user-123
	// Content Type: application/json
	// Accept Encoding: [gzip deflate]
	// Path Parameter:
	//   User ID: 6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91
	// Query Parameters:
	//   User Name: John Doe
	//   Profile: John Doe (john@example.com), Age: 30, Gender: male
	//   Postal Code: 12345
	//   Page: 1/20
	//
	// Body:
	//   Bio: Software developer passionate about Go programming
}
