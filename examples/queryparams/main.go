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

// SearchUsersRequest demonstrates nested query parameters with validation.
type SearchUsersRequest struct {
	QueryParams struct {
		Search string
		Filter struct {
			User struct {
				Name     string `validate:"required"`
				Email    string
				Age      uint8 `validate:"required,gte=18,lte=100"`
				Location struct {
					City     string
					Postcode string
				}
				Profile struct {
					Age struct {
						Min uint8
						Max uint8
					}
				}
				Interests []string
			}
		}
		Page struct {
			Size   int `validate:"min=1,max=100"`
			Number int `validate:"min=1"`
		}
	} `goReq:"query"`
}

func main() {
	// Simulate a GET request with complex query parameters.
	url := "/users?" +
		"search=john&" +
		"page[size]=20&" +
		"page[number]=1&" +
		"filter[user][name]=John%20Doe&" +
		"filter[user][email]=john@example.com&" +
		"filter[user][age]=30&" +
		"filter[user][location][city]=New%20York&" +
		"filter[user][location][postcode]=10001&" +
		"filter[user][profile][age][min]=25&" +
		"filter[user][profile][age][max]=40&" +
		"filter[user][interests]=coding,reading,traveling"

	req := httptest.NewRequest(http.MethodGet, url, nil)

	// Build the binder once (e.g. at startup) and reuse it for every request.
	binder, err := reqbind.New(reqbind.Config{})
	if err != nil {
		log.Fatalf("Error building binder: %v", err)
	}

	// Bind and validate.
	request := &SearchUsersRequest{}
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
	fmt.Printf("Search Term: %s\n", request.QueryParams.Search)
	fmt.Printf("User: %s (%s), Age: %d\n",
		request.QueryParams.Filter.User.Name,
		request.QueryParams.Filter.User.Email,
		request.QueryParams.Filter.User.Age)
	fmt.Printf("Location: %s, %s\n",
		request.QueryParams.Filter.User.Location.City,
		request.QueryParams.Filter.User.Location.Postcode)
	fmt.Printf("Age Range: %d - %d\n",
		request.QueryParams.Filter.User.Profile.Age.Min,
		request.QueryParams.Filter.User.Profile.Age.Max)
	fmt.Printf("Interests: %v\n", request.QueryParams.Filter.User.Interests)
	fmt.Printf("Page: %d/%d\n", request.QueryParams.Page.Number, request.QueryParams.Page.Size)

	// Output:
	// Search Term: john
	// User: John Doe (john@example.com), Age: 30
	// Location: New York, 10001
	// Age Range: 25 - 40
	// Interests: [coding reading traveling]
	// Page: 1/20
}
