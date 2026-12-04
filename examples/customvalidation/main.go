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
	"time"

	"github.com/go-playground/validator/v10"
	"go.companyinfo.dev/go-reqbind"
)

// CustomValidationRequest demonstrates custom validation functions.
type CustomValidationRequest struct {
	Body struct {
		// Custom validation: age must be even (example validation)
		Age int `json:"age" validate:"is-even"`
		// Custom validation: birth year must be in the past
		BirthYear int `json:"birth_year" validate:"past-year"`
	} `goReq:"body"`
}

// isEven validates that a number is even (example custom validation).
func isEven(fl validator.FieldLevel) bool {
	if num, ok := fl.Field().Interface().(int); ok {
		return num%2 == 0
	}
	return false
}

// isPastYear validates that a year is in the past.
func isPastYear(fl validator.FieldLevel) bool {
	if year, ok := fl.Field().Interface().(int); ok {
		return year < time.Now().Year()
	}
	return false
}

func main() {
	// Simulate a POST request.
	body := `{
		"age": 30,
		"birth_year": 1994
	}`

	req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	// Register custom validations once, when the binder is built.
	binder, err := reqbind.New(reqbind.Config{
		CustomValidations: map[string]validator.Func{
			"is-even":   isEven,
			"past-year": isPastYear,
		},
	})
	if err != nil {
		log.Fatalf("Error building binder: %v", err)
	}

	// Bind and validate.
	request := &CustomValidationRequest{}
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

	// Use the validated data.
	fmt.Printf("Age: %d (is even: %v)\n", request.Body.Age, request.Body.Age%2 == 0)
	fmt.Printf("Birth Year: %d (is past: %v)\n", request.Body.BirthYear, request.Body.BirthYear < time.Now().Year())

	// Output:
	// Age: 30 (is even: true)
	// Birth Year: 1994 (is past: true)
}
