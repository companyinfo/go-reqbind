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
	"fmt"
	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestUnmarshal_QueryParams_With_Struct_Names tests query parameter unmarshaling using struct field names.
func TestUnmarshal_QueryParams_With_Struct_Names(t *testing.T) {
	type MyRequest struct {
		QueryParams struct {
			Search string
			Filter struct {
				User struct {
					UserID    string
					Name      string
					BirthDate string
					Profile   struct {
						FirstName string
						LastName  string
						Email     string
						Age       uint8
					}
					Address struct {
						Postcode string
					}
					ProfileSummary struct {
						Age struct {
							Min uint8
							Max uint8
						}
					}
					Interests []string
					Tags      []string
				}
			}
			Page struct {
				Size   int
				Number int
			}
		} `goReq:"query"`
	}

	myReq := &MyRequest{}

	encodedName, err := url.Parse("John Michael O'Brien-Smith")
	if err != nil {
		t.Fatal(err)
	}
	target := fmt.Sprintf("/api/users?"+
		"page[size]=20&page[number]=1&"+
		"search=john&"+
		"filter[user][userID]=6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91&"+
		"filter[user][birthDate]=1994-05-21&"+
		"filter[user][profile][firstName]=John&"+
		"filter[user][profile][lastName]=Doe&"+
		"filter[user][profile][email]=john@example.com&"+
		"filter[user][profile][age]=29&"+
		"filter[user][address][postcode]=1020AB&"+
		"filter[user][profileSummary][age][min]=25&"+
		"filter[user][profileSummary][age][max]=35&"+
		// Test for []string values with comma separation, and also escaping comma based on type of the field.
		"filter[user][interests]=coding,reading,traveling&"+
		"filter[user][tags]=,&"+
		"filter[user][name]=%s", encodedName)

	r := httptest.NewRequest(
		http.MethodGet,
		target,
		nil)

	e := Unmarshal(*r, myReq, "")
	assert.NoError(t, e)
	assert.Equal(t, 20, myReq.QueryParams.Page.Size)
	assert.Equal(t, 1, myReq.QueryParams.Page.Number)
	assert.Equal(t, "john", myReq.QueryParams.Search)
	assert.Equal(t, "6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91", myReq.QueryParams.Filter.User.UserID)
	assert.Equal(t, "1994-05-21", myReq.QueryParams.Filter.User.BirthDate)
	assert.Equal(t, "John", myReq.QueryParams.Filter.User.Profile.FirstName)
	assert.Equal(t, "Doe", myReq.QueryParams.Filter.User.Profile.LastName)
	assert.Equal(t, "john@example.com", myReq.QueryParams.Filter.User.Profile.Email)
	assert.Equal(t, uint8(29), myReq.QueryParams.Filter.User.Profile.Age)
	assert.Equal(t, "1020AB", myReq.QueryParams.Filter.User.Address.Postcode)
	assert.Equal(t, uint8(25), myReq.QueryParams.Filter.User.ProfileSummary.Age.Min)
	assert.Equal(t, uint8(35), myReq.QueryParams.Filter.User.ProfileSummary.Age.Max)
	assert.Equal(t, len(myReq.QueryParams.Filter.User.Interests), 3)
	assert.Nil(t, myReq.QueryParams.Filter.User.Tags)
	assert.Equal(t, "John Michael O'Brien-Smith", myReq.QueryParams.Filter.User.Name)
}

func TestUnmarshal_QueryParams_With_Struct_Tags(t *testing.T) {
	type MyRequest struct {
		QueryParams struct {
			Search string `goReq:"search"`
			Filter struct {
				User struct {
					ID      string `goReq:"userID"`
					Summary struct {
						Age struct {
							Min uint8 `goReq:"min"`
							Max uint8 `goReq:"max"`
						} `goReq:"ageRange"`
					} `goReq:"profileSummary"`
				}
			}
		} `goReq:"query"`
	}

	myReq := &MyRequest{}

	target := fmt.Sprintf("/api/users?" +
		"search=john&" +
		"filter[user][userID]=6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91&" +
		"filter[user][profileSummary][ageRange][min]=18&" +
		"filter[user][profileSummary][ageRange][max]=120&")

	r := httptest.NewRequest(
		http.MethodGet,
		target,
		nil)

	e := Unmarshal(*r, myReq, "")
	assert.NoError(t, e)
	assert.Equal(t, "john", myReq.QueryParams.Search)
	assert.Equal(t, "6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91", myReq.QueryParams.Filter.User.ID)
	assert.Equal(t, uint8(18), myReq.QueryParams.Filter.User.Summary.Age.Min)
	assert.Equal(t, uint8(120), myReq.QueryParams.Filter.User.Summary.Age.Max)
}

func TestUnmarshal_QueryParams_With_Names_And_Tags(t *testing.T) {
	type MyRequest struct {
		QueryParams struct {
			Search string
			Filter struct {
				User struct {
					ID      string `goReq:"userID"`
					Profile struct {
						FirstName string
						LastName  string
						Email     string
						Age       uint8
					}
					Summary struct {
						Age struct {
							Min uint8
							Max uint8
						} `goReq:"ageRange"`
					} `goReq:"profileSummary"`
					Interests []string
					Tags      []string
				}
			}
		} `goReq:"query"`
	}

	myReq := &MyRequest{}

	target := fmt.Sprintf("/api/users?" +
		"search=john&" +
		"filter[user][userID]=6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91&" +
		"filter[user][profile][firstName]=John&" +
		"filter[user][profile][lastName]=Doe&" +
		"filter[user][profile][email]=john@example.com&" +
		"filter[user][profile][age]=29&" +
		"filter[user][profileSummary][ageRange][min]=25&" +
		"filter[user][profileSummary][ageRange][max]=35&" +
		"filter[user][interests]=coding,reading,traveling&" +
		"filter[user][tags]=,&")

	r := httptest.NewRequest(
		http.MethodGet,
		target,
		nil)

	e := Unmarshal(*r, myReq, "")
	assert.NoError(t, e)
	assert.Equal(t, "john", myReq.QueryParams.Search)
	assert.Equal(t, "6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91", myReq.QueryParams.Filter.User.ID)
	assert.Equal(t, "John", myReq.QueryParams.Filter.User.Profile.FirstName)
	assert.Equal(t, "Doe", myReq.QueryParams.Filter.User.Profile.LastName)
	assert.Equal(t, "john@example.com", myReq.QueryParams.Filter.User.Profile.Email)
	assert.Equal(t, uint8(29), myReq.QueryParams.Filter.User.Profile.Age)
	assert.Equal(t, uint8(25), myReq.QueryParams.Filter.User.Summary.Age.Min)
	assert.Equal(t, uint8(35), myReq.QueryParams.Filter.User.Summary.Age.Max)
	assert.Equal(t, len(myReq.QueryParams.Filter.User.Interests), 3)
	assert.Nil(t, myReq.QueryParams.Filter.User.Tags)
}

func TestUnmarshal_QueryParams_With_Pointers(t *testing.T) {
	type MyRequest struct {
		QueryParams struct {
			Filter struct {
				User struct {
					Age struct {
						Min *int
						Max *int
					}
				}
			}
		} `goReq:"query"`
	}

	myReq := &MyRequest{}

	target := fmt.Sprintf("/api/users?" +
		"filter[user][age][min]=25")

	r := httptest.NewRequest(
		http.MethodGet,
		target,
		nil)

	ve, e := UnmarshalAndValidate(*r, myReq, nil)
	assert.NoError(t, e)
	assert.Empty(t, ve)
	assert.Equal(t, 25, *myReq.QueryParams.Filter.User.Age.Min)
	assert.Nil(t, myReq.QueryParams.Filter.User.Age.Max)
}

func TestUnmarshal_QueryParams_With_Maps(t *testing.T) {
	type MyRequest struct {
		QueryParams struct {
			Filter struct {
				Metadata map[string]any
			}
		} `goReq:"query"`
	}

	myReq := &MyRequest{}

	target := fmt.Sprintf("/api/users?" +
		"filter[metadata][reportType]=general-report&&filter[metadata][domain]=nl")

	r := httptest.NewRequest(
		http.MethodGet,
		target,
		nil)

	ve, e := UnmarshalAndValidate(*r, myReq, nil)
	assert.NoError(t, e)
	assert.Empty(t, ve)
	assert.Equal(t, "general-report", myReq.QueryParams.Filter.Metadata["reportType"])
	assert.Equal(t, "nl", myReq.QueryParams.Filter.Metadata["domain"])
}

func TestUnmarshal_Body(t *testing.T) {
	type MyRequest struct {
		Body struct {
			FirstName string `json:"firstName,omitempty"`
			LastName  string `json:"lastName,omitempty"`
			Email     string `json:"email,omitempty"`
			Phone     string `json:"phone,omitempty"`
			User      struct {
				Name    string `json:"name,omitempty"`
				Address struct {
					PostalCode string `json:"postcode,omitempty"`
					City       string `json:"city,omitempty"`
				} `json:"address,omitempty"`
			} `json:"user,omitempty"`
		} `goReq:"body"`
	}

	myReq := &MyRequest{}
	bodyReader := strings.NewReader(`{"firstName": "John","lastName": "Doe","email": "john@example.com","phone": "+1234567890","user":{"name":"John Doe","address":{"postcode":"1020AB","city": "Amsterdam"}}}`)

	r := httptest.NewRequest(
		http.MethodPost,
		"/users",
		bodyReader)

	e := Unmarshal(*r, myReq, "")
	assert.NoError(t, e)
	assert.Equal(t, "John", myReq.Body.FirstName)
	assert.Equal(t, "Doe", myReq.Body.LastName)
	assert.Equal(t, "john@example.com", myReq.Body.Email)
	assert.Equal(t, "+1234567890", myReq.Body.Phone)
	assert.Equal(t, "John Doe", myReq.Body.User.Name)
	assert.Equal(t, "Amsterdam", myReq.Body.User.Address.City)
	assert.Equal(t, "1020AB", myReq.Body.User.Address.PostalCode)
}

func TestUnmarshal_Header(t *testing.T) {
	type MyRequest struct {
		Header struct {
			UserID         string   `goReq:"X-User-Id"`
			ContentType    string   `goReq:"Content-type"`
			AcceptEncoding []string `goReq:"accept-encoding"`
		} `goReq:"header"`
	}

	myReq := &MyRequest{}

	r := httptest.NewRequest(
		http.MethodPost,
		"/api/users",
		nil)
	r.Header.Add("x-user-Id", "user-123")
	r.Header.Add("Content-type", "application/json")
	r.Header.Add("Accept-Encoding", "gzip")
	r.Header.Add("Accept-encoding", "deflate")
	r.Header.Add("accept-encoding", "br")

	e := Unmarshal(*r, myReq, "")
	assert.NoError(t, e)
	assert.Equal(t, "user-123", myReq.Header.UserID)
	assert.Equal(t, "application/json", myReq.Header.ContentType)
	assert.Equal(t, "gzip", myReq.Header.AcceptEncoding[0])
	assert.Equal(t, "deflate", myReq.Header.AcceptEncoding[1])
	assert.Equal(t, "br", myReq.Header.AcceptEncoding[2])
}

func TestUnmarshal_PathParams(t *testing.T) {
	type MyRequest struct {
		PathParams struct {
			UserID string `goReq:"userID"`
			Year   string `goReq:"year"`
		} `goReq:"path"`
	}

	myReq := &MyRequest{}

	r := httptest.NewRequest(
		http.MethodGet,
		"/api/users/6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91/profile/2024",
		nil)

	urlTemplate := "/api/users/:userID/profile/:year"
	e := Unmarshal(*r, myReq, urlTemplate)
	assert.NoError(t, e)
	assert.Equal(t, "6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91", myReq.PathParams.UserID)
	assert.Equal(t, "2024", myReq.PathParams.Year)
}

// TestUnmarshal_FullParams tests unmarshaling and validation with all request parts combined.
func TestUnmarshal_FullParams(t *testing.T) {
	type MyRequest struct {
		Header struct {
			UserID         string   `goReq:"X-User-Id" validate:"required"`
			ContentType    string   `goReq:"Content-Type"`
			AcceptEncoding []string `goReq:"Accept-Encoding"`
		} `goReq:"header"`
		PathParams struct {
			UserID string `goReq:"userID" validate:"uuid"`
		} `goReq:"path"`
		QueryParams struct {
			Filter struct {
				User struct {
					Name    string `validate:"required"`
					Profile struct {
						FirstName string `validate:"required,min=4,max=15"`
						LastName  string `validate:"required,min=2,max=20"`
						Email     string `validate:"required,email"`
						Age       uint8  `validate:"required,numeric,gte=0,lte=130"`
						Gender    string `validate:"omitempty,oneof=male female prefer_not_to"`
					}
					Address struct {
						Postcode string `validate:"omitempty,len=6,numeric"`
					}
				}
			}
			Page struct {
				Size   int
				Number int
			}
		} `goReq:"query"`
	}

	myReq := &MyRequest{}

	r := httptest.NewRequest(
		http.MethodGet,
		"/api/users/6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91?"+
			"page[size]=20&page[number]=1&"+
			"filter[user][name]=JohnDoe&"+
			"filter[user][profile][firstName]=John&"+
			"filter[user][profile][lastName]=Doe&"+
			"filter[user][profile][email]=john@example.com&"+
			"filter[user][profile][age]=29",
		nil)
	r.Header.Add("Content-Type", "application/json")
	r.Header.Add("X-User-Id", "user-123")
	r.Header.Add("Accept-Encoding", "gzip")
	r.Header.Add("Accept-Encoding", "deflate")
	r.Header.Add("Accept-Encoding", "br")

	urlTemplate := "/api/users/:userID"

	options := &Options{
		URLTemplate: urlTemplate,
	}
	ve, e := UnmarshalAndValidate(*r, myReq, options)
	assert.NoError(t, e)
	assert.Equal(t, len(ve), 0)
}

// TestUnmarshal_InvalidQueryParams tests that malformed query strings return errors.
func TestUnmarshal_InvalidQueryParams(t *testing.T) {
	type MyRequest struct {
		SearchParams struct {
			Filter struct {
				User struct {
					Name    string
					Profile struct {
						Name string
					}
				}
			}
		} `goReq:"query"`
	}

	myReq := &MyRequest{}
	var req []*http.Request

	r1 := httptest.NewRequest(
		http.MethodGet,
		"/api/users?"+
			"filter[user][name=john&"+
			"filter[user][profile][name]=John&",
		nil)
	req = append(req, r1)

	r2 := httptest.NewRequest(
		http.MethodGet,
		"/api/users?"+
			"filter[user][name]=john&"+
			"filter[user[profile[name]]]=John&",
		nil)
	req = append(req, r2)

	r3 := httptest.NewRequest(
		http.MethodGet,
		"/api/users?"+
			"filter[user][name]=john&"+
			"filter[user][profile[name]]=John&",
		nil)
	req = append(req, r3)

	for _, r := range req {
		e := Unmarshal(*r, myReq, "")
		assert.Error(t, e)
	}
}

func TestUnmarshal_InvalidPathParams(t *testing.T) {
	type MyRequest struct {
		GetOrderParams struct {
			UserID string `goReq:"userID" validate:"ulid"`
		} `goReq:"path"`
	}

	myReq := &MyRequest{}

	r := httptest.NewRequest(
		http.MethodGet,
		"/api/users/01J19VF2ZF1ZFZR0CRQG3",
		nil)

	urlTemplate := "/api/users/:userID"

	options := &Options{
		URLTemplate: urlTemplate,
	}
	ve, e := UnmarshalAndValidate(*r, myReq, options)
	assert.Nil(t, e)
	assert.Equal(t, ve[0].Source.Parameter, "userID")
	assert.Contains(t, ve[0].Detail, "ulid")
}

func TestUnmarshal_GetRequestValidation(t *testing.T) {
	type MyRequest struct {
		Header struct {
			RequestType    string   `goReq:"-" validate:"required"`
			UserID         string   `goReq:"X-User-Id" validate:"required"`
			ContentType    string   `goReq:"Content-Type"`
			AcceptEncoding []string `goReq:"Accept-Encoding"`
		} `goReq:"header"`
		PathParams struct {
			UserID string `goReq:"userID" validate:"uuid"`
		} `goReq:"path"`
		SearchParams struct {
			Filter struct {
				User struct {
					Name    string `validate:"required"`
					Profile struct {
						FirstName string `validate:"required,min=4,max=15"`
						LastName  string `validate:"required,min=2,max=20"`
						Email     string `validate:"required,email"`
						Age       uint8  `validate:"required,numeric,gte=0,lte=130"`
						Gender    string `validate:"omitempty,oneof=male female prefer_not_to"`
					}
					Address struct {
						Postcode string `validate:"omitempty,len=6,numeric"`
					}
				}
			}
			Page struct {
				Size   int
				Number int
			}
		} `goReq:"query"`
		Body struct{} `goReq:"body,omitempty"`
	}

	myReq := &MyRequest{}

	r := httptest.NewRequest(
		http.MethodGet,
		"/api/users/1234567?"+
			"page[size]=20&page[number]=1&"+
			"filter[user][profile][firstName]=Bob&filter[user][profile][email]=invalid&"+
			"filter[user][profile][age]=55",
		nil)
	r.Header.Add("Content-Type", "application/json")
	r.Header.Add("Accept-Encoding", "gzip")
	r.Header.Add("Accept-Encoding", "deflate")
	r.Header.Add("Accept-Encoding", "br")

	urlTemplate := "/api/users/:userID"

	options := &Options{
		URLTemplate:       urlTemplate,
		CustomValidations: nil,
	}
	ve, e := UnmarshalAndValidate(*r, myReq, options)
	assert.Nil(t, e)
	assert.Equal(t, 7, len(ve))
	assert.Equal(t, ve[0].Source.Header, "RequestType")
	assert.Contains(t, ve[0].Detail, "required")
	assert.Equal(t, ve[1].Source.Header, "X-User-Id")
	assert.Contains(t, ve[1].Detail, "required")
	assert.Equal(t, ve[2].Source.Parameter, "userID")
	assert.Contains(t, ve[2].Detail, "uuid")
	assert.Equal(t, ve[3].Source.Parameter, "filter[user][name]")
	assert.Contains(t, ve[3].Detail, "required")
	assert.Equal(t, ve[4].Source.Parameter, "filter[user][profile][firstName]")
	assert.Contains(t, ve[4].Detail, "min")
	assert.Equal(t, ve[6].Source.Parameter, "filter[user][profile][email]")
	assert.Contains(t, ve[6].Detail, "email")
}

func TestUnmarshal_PostRequestValidation(t *testing.T) {
	type MyRequest struct {
		Body struct {
			FirstName string `json:"firstName" validate:"required"`
			LastName  string `json:"lastName,omitempty"`
			Email     string `json:"email,omitempty"`
			Phone     string `json:"phone,omitempty"`
			User      struct {
				Name    string `json:"name" validate:"required,min=4"`
				Address struct {
					PostCode string `json:"postcode,omitempty"`
					City     string `json:"city,omitempty"`
				} `json:"address,omitempty"`
			} `json:"user,omitempty"`
		} `goReq:"body"`
	}

	myReq := &MyRequest{}
	bodyReader := strings.NewReader(`{"lastName": "Doe","email": "john@example.com","phone": "+1234567890","user":{"name":"Bob","address":{"postcode":"1020AB","city": "Amsterdam"}}}`)

	r := httptest.NewRequest(
		http.MethodPost,
		"/users",
		bodyReader)

	options := &Options{
		CustomValidations: map[string]validator.Func{
			"is-even": isEven,
		},
	}
	ve, e := UnmarshalAndValidate(*r, myReq, options)
	assert.Nil(t, e)
	assert.Equal(t, 2, len(ve))
	assert.Equal(t, ve[0].Source.Pointer, "/firstName")
	assert.Contains(t, ve[0].Detail, "required")
	assert.Equal(t, ve[1].Source.Pointer, "/user/name")
	assert.Contains(t, ve[1].Detail, "min")
}

func TestUnmarshal_PostRequestSliceValidationError(t *testing.T) {
	type MyRequest struct {
		Body struct {
			Users []struct {
				Profiles []struct {
					Name string `json:"name" validate:"required,min=4"`
				} `json:"profiles" validate:"required,dive"`
			} `json:"users" validate:"required,dive"`
		} `goReq:"body"`
	}

	myReq := &MyRequest{}
	bodyReader := strings.NewReader(`{"users":[{"profiles":[{"name":"I'm correct"},{"name":"no"}]}]}`)

	r := httptest.NewRequest(
		http.MethodPost,
		"/users",
		bodyReader)

	options := &Options{}
	ve, e := UnmarshalAndValidate(*r, myReq, options)
	assert.Nil(t, e)
	assert.Equal(t, 1, len(ve))
	assert.Equal(t, ve[0].Source.Pointer, "/users/0/profiles/1/name")
	assert.Equal(t, ve[0].Detail, "Key: '/users/0/profiles/1/name' Error:Field validation for 'name' failed on the 'min' tag")
}

// isEven is an example custom validation function that checks if a number is even.
func isEven(fl validator.FieldLevel) bool {
	if num, ok := fl.Field().Interface().(int); ok {
		return num%2 == 0
	}
	return false
}
