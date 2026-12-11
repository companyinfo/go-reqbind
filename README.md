# Go-Reqbind

[![Go Reference](https://pkg.go.dev/badge/go.companyinfo.dev/go-reqbind.svg)](https://pkg.go.dev/go.companyinfo.dev/go-reqbind)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](./LICENSE)

> Go-Reqbind is a Go library that automatically unmarshals HTTP requests into structured Go types and validates them using go-playground/validator. It supports extracting data from headers, query parameters, path parameters, and request bodies -- all driven by struct tags.

## Table of Contents

- [Features](#features)
- [Installation](#installation)
- [Quick Start](#quick-start)
- [Usage](#usage)
  - [Basic Concepts](#basic-concepts)
  - [Query Parameters](#1-query-parameters)
  - [Headers](#2-headers)
  - [Path Parameters](#3-path-parameters)
  - [Request Body](#4-request-body)
  - [Complete Example](#5-complete-example-combining-all-request-parts)
  - [Using Go-Reqbind with gin](#6-using-go-reqbind-with-gin)
  - [Default Values](#7-default-values)
- [Validation](#validation)
  - [Validation Error Response](#validation-error-response)
  - [Custom Validations](#custom-validations)
- [API Reference](#api-reference)
- [Field Name Resolution](#field-name-resolution)
- [Supported Types](#supported-types)
- [Error Handling](#error-handling)
- [Known Limits](#known-limits)
- [Examples](#examples)
- [Changelog](#changelog)
- [Contributing](#contributing)
- [License](#license)
- [Acknowledgments](#acknowledgments)

## Features

- 🔄 **Automatic Unmarshaling**: Extract data from headers, query parameters, path parameters, and request bodies into Go structs
- ✅ **Built-in Validation**: Integrated with [go-playground/validator](https://github.com/go-playground/validator) for robust validation
- 🎯 **Custom Validations**: Register custom validation functions, struct-level validations and aliases
- 📝 **Nested Structures**: Handle complex nested query parameters and JSON bodies
- 🔍 **Addressable Errors**: Every violation carries the failing rule, the request name, and a JSON pointer, query parameter or header
- 🧭 **Clear Error Contract**: Client mistakes, unreadable bodies and server bugs are told apart by the return values
- ⚡ **Long-lived Binder**: One validator per process, safe for concurrent use
- 🏷️ **Flexible Tagging**: Use struct tags to map request data to struct fields
- 🧩 **Default Values**: Per-field `default` tags, overridable per Binder and request type

## Installation

```bash
go get go.companyinfo.dev/go-reqbind
```

## Quick Start

```go
package main

import (
    "encoding/json"
    "errors"
    "log"
    "net/http"

    "go.companyinfo.dev/go-reqbind"
)

type CreateUserRequest struct {
    Body struct {
        Name  string `json:"name" validate:"required,min=3"`
        Email string `json:"email" validate:"required,email"`
    } `goReq:"body"`
}

// Build the binder once, at startup, and share it: it is safe for concurrent use.
var binder *reqbind.Binder

func main() {
    var err error
    binder, err = reqbind.New(reqbind.Config{MaxBodyBytes: 1 << 20})
    if err != nil {
        log.Fatal(err)
    }
    http.HandleFunc("POST /users", handler)
    log.Fatal(http.ListenAndServe(":8080", nil))
}

func handler(w http.ResponseWriter, r *http.Request) {
    req := &CreateUserRequest{}

    violations, err := binder.Bind(r, req, nil)
    switch {
    case errors.Is(err, reqbind.ErrEmptyBody),
        errors.Is(err, reqbind.ErrInvalidJSON),
        errors.Is(err, reqbind.ErrBodyTooLarge):
        http.Error(w, "unreadable request body", http.StatusBadRequest) // the body cannot be read
        return
    case err != nil:
        http.Error(w, "internal error", http.StatusInternalServerError) // a bug on the server side
        return
    case len(violations) > 0:
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusBadRequest) // the client is at fault
        _ = json.NewEncoder(w).Encode(violations)
        return
    }

    // Use req.Body.Name and req.Body.Email
}
```

## Usage

### Basic Concepts

Go-Reqbind uses struct tags on the **top-level** fields of the target struct (the *containers*) to decide which part of the HTTP request each one is bound from:

- `goReq:"header"` - Extract from HTTP headers
- `goReq:"query"` - Extract from query parameters
- `goReq:"path"` - Extract from path parameters (needs `BindOptions.PathParam` or `BindOptions.URLTemplate`)
- `goReq:"body"` - Extract from the request body (JSON); `goReq:"body,omitempty"` also accepts an empty body

The container a field sits in, and nothing else, decides where a violation is reported (`Source.Pointer`, `Source.Parameter` or `Source.Header`). Fields outside any container are not bound, but they are validated.

### 1. Query Parameters

Go-Reqbind supports nested query parameters using bracket notation (e.g., `filter[user][name]=value`). Key names and inner keys may contain letters, digits, `_` and `-`.

#### Example 1: Simple Query Parameters

```go
type SearchRequest struct {
    QueryParams struct {
        Name   string
        Page   int
        Limit  int
    } `goReq:"query"`
}

// URL: /search?name=john&page=1&limit=10
```

#### Example 2: Nested Query Parameters

```go
type FilterRequest struct {
    QueryParams struct {
        Filter struct {
            User struct {
                Name  string
                Email string
            }
        }
        Page struct {
            Size   int
            Number int
        }
    } `goReq:"query"`
}

// URL: /users?filter[user][name]=John&filter[user][email]=john@example.com&page[size]=20&page[number]=1
```

#### Example 3: Using Custom Field Names with Tags

You can use the `goReq` tag to map query parameters to different struct field names:

```go
type MyRequest struct {
    QueryParams struct {
        Name   string `goReq:"name"`
        Filter struct {
            User struct {
                ID      string `goReq:"userID"`
                Profile struct {
                    Age struct {
                        Min uint8 `goReq:"min"`
                        Max uint8 `goReq:"max"`
                    } `goReq:"age_range"`
                } `goReq:"profile"`
            }
        }
    } `goReq:"query"`
}

// URL: /users?name=john&filter[user][userID]=123&filter[user][profile][age_range][min]=18&filter[user][profile][age_range][max]=65
```

#### Example 4: Arrays in Query Parameters

A slice field takes comma-separated values; each element is converted to the element type. A repeated key adds its elements in order, so `?ids=1,2&ids=3` binds `[1 2 3]`. A scalar field receives all values of a repeated key joined with `,`, so `?page=1&page=2` is a type error for an `int`.

```go
type SearchRequest struct {
    QueryParams struct {
        Filter struct {
            User struct {
                Interests []string
                IDs       []int `goReq:"ids"`
            }
        }
    } `goReq:"query"`
}

// URL: /search?filter[user][interests]=coding,reading,traveling&filter[user][ids]=1,2,3
```

#### Example 5: Pointers for Optional Values

```go
type FilterRequest struct {
    QueryParams struct {
        Filter struct {
            Year struct {
                Min *int
                Max *int
            }
        }
    } `goReq:"query"`
}

// URL: /search?filter[year][min]=2021
// Min will be set to 2021, Max will be nil
```

#### Example 6: Maps in Query Parameters

The last inner key on a map field is the map key. An `any` element receives the value as a string; any other element type is converted like a scalar field.

```go
type SearchRequest struct {
    QueryParams struct {
        Filter struct {
            Metadata map[string]any
        }
    } `goReq:"query"`
}

// URL: /search?filter[metadata][reportType]=general-report&filter[metadata][domain]=nl
```

#### Unknown and malformed keys

- A key that parses but names nothing bindable (no such field, an inner key on a scalar, a key that stops at a struct, a `goReq:"-"` or unexported field) is **ignored** by default, so cache busters like `?_=123` do no harm. With `BindOptions.DisallowUnknownQuery` it becomes a violation with `Tag: "unknown"`.
- A key sent without a value (`?page=`, `?page`, `?filter[status]=`, or one blank value among repeated keys) is a violation with `Tag: "empty"`, whatever the field type and even when the field has a default. A blank value is a client mistake, not a request for the default.
- A key that does not parse (`filter[]`, `filter[a`, `filter]a[`, `[a]`, `a[b]c`, other characters) is **always** a violation with `Tag: "malformed"` and the raw key in `Source.Parameter`.

### 2. Headers

Extract HTTP headers into struct fields. Header matching is case-insensitive.

```go
type MyRequest struct {
    Header struct {
        UserID         string   `goReq:"X-User-Id" validate:"required"`
        ContentType    string   `goReq:"Content-Type"`
        AcceptEncoding []string `goReq:"Accept-Encoding"`
        RetryCount     int      `goReq:"X-Retry-Count"`
    } `goReq:"header"`
}

// Headers:
// X-User-Id: user-123
// Content-Type: application/json
// Accept-Encoding: gzip
// Accept-Encoding: deflate
```

**Note**:
- Header names are matched case-insensitively.
- A scalar field receives **all** values of the header joined with `,`. So a header sent twice (`X-Retry-Count: 1` and `X-Retry-Count: 2`) gives `"1,2"`, which is a type error for an `int` field.
- A slice field receives one element per header value, each converted on its own. A single value is **not** split on commas (`Accept-Encoding: gzip, br` is one element).
- A field without a `goReq` tag matches the header named after its Go name (`Accept` → `Accept`).
- Use `goReq:"-"` to skip a field during unmarshaling but still validate it.

### 3. Path Parameters

Path parameters come from your router through `BindOptions.PathParam` (for gin, pass `ctx.Param`; for Go 1.22+ `net/http` patterns, `r.PathValue`), or are extracted from `r.URL.Path` with `BindOptions.URLTemplate`. `PathParam` takes precedence when both are set.

```go
type GetUserProfileRequest struct {
    PathParams struct {
        UserID string `goReq:"userID" validate:"uuid"`
        Year   int    `goReq:"year"`
    } `goReq:"path"`
}

// URL: /api/users/6f3c1b3e-9d42-4f7a-8b8a-3b8d2e2e7c91/profile/2024

// With the router's lookup:
violations, err := binder.Bind(r, req, &reqbind.BindOptions{PathParam: r.PathValue})

// Or with a template:
violations, err := binder.Bind(r, req, &reqbind.BindOptions{
    URLTemplate: "/api/users/:userID/profile/:year",
})
```

**Note**:
- A path value that does not convert (e.g. `abc` for an `int`) is a violation with `Tag: "type"`.
- A path parameter the route does not supply is a **server error**: the route and the struct disagree. An empty value counts as missing (gin cannot tell the two apart), so a path parameter can never bind as `""`.
- A path container with neither `PathParam` nor `URLTemplate` set is a server error.
- `URLTemplate` matches as a **prefix**; see [Known Limits](#known-limits).

### 4. Request Body

Extract the JSON request body into struct fields. Uses standard `json` tags and `encoding/json` rules. The body container may be a struct or a pointer to a struct.

```go
type CreateUserProfileRequest struct {
    Body struct {
        FirstName string `json:"firstName" validate:"required,min=2"`
        LastName  string `json:"lastName" validate:"required,min=2"`
        Email     string `json:"email" validate:"required,email"`
        Phone     string `json:"phone,omitempty"`
        Address   struct {
            Street   string `json:"street,omitempty"`
            City     string `json:"city,omitempty"`
            Postcode string `json:"postcode,omitempty"`
            Country  string `json:"country,omitempty"`
        } `json:"address,omitempty"`
    } `goReq:"body"`
}

// Request Body:
// {
//   "firstName": "John",
//   "lastName": "Doe",
//   "email": "john@example.com",
//   "phone": "+1234567890",
//   "address": {
//     "street": "123 Main St",
//     "city": "New York",
//     "postcode": "10001",
//     "country": "USA"
//   }
// }
```

**Note**:
- The body is read once per `Bind`, through `http.MaxBytesReader` when `Config.MaxBodyBytes` is set.
- A member of the wrong JSON type is a violation with `Tag: "type"` and its pointer. With `Config.DisallowUnknownFields`, a member no field accepts is a violation with `Tag: "unknown"`; by default it is ignored.
- An empty body (no bytes, or only whitespace) is `ErrEmptyBody`, unless `BindOptions.EmptyBodyIsZero` is set or the container is tagged `goReq:"body,omitempty"`: then the container is the zero value and is still validated.
- `BindOptions.RestoreBody` puts the bytes back on `r.Body`, so a later reader still sees them.
- A failed decode leaves the target's body container untouched.
- JSON:API documents need no special casing: a failure in `{"data":{"type":…,"attributes":{"sizeBytes":…}}}` points at `/data/attributes/sizeBytes`.

### 5. Complete Example: Combining All Request Parts

```go
type GetUserRequest struct {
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
                    FirstName string `validate:"required,min=2,max=50"`
                    LastName  string `validate:"required,min=2,max=50"`
                    Email     string `validate:"required,email"`
                    Age       uint8  `validate:"required,gte=18,lte=120"`
                    Gender    string `validate:"omitempty,oneof=male female prefer_not_to"`
                }
                Address struct {
                    Postcode string `validate:"omitempty,len=5"`
                }
            }
        }
        Page struct {
            Size   int
            Number int
        }
    } `goReq:"query"`
}

func handler(w http.ResponseWriter, r *http.Request) {
    req := &GetUserRequest{}

    violations, err := binder.Bind(r, req, &reqbind.BindOptions{
        URLTemplate: "/api/users/:userID",
    })
    if err != nil {
        // See Error Handling: a sentinel means an unreadable body, anything else is a server bug.
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }

    if len(violations) > 0 {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(http.StatusBadRequest)
        _ = json.NewEncoder(w).Encode(violations)
        return
    }

    // Process the request
    // Access: req.Header.UserID, req.PathParams.UserID, req.QueryParams.Filter.User.Name, etc.
}
```

### 6. Using Go-Reqbind with gin

Pass gin's `ctx.Request` and `ctx.Param`; the library itself does not depend on gin.

```go
router.PUT("/documents/:documentID", func(ctx *gin.Context) {
    req := &UpdateDocumentRequest{}
    violations, err := binder.Bind(ctx.Request, req, &reqbind.BindOptions{PathParam: ctx.Param})
    // handle violations and err as in the Quick Start
})
```

A runnable version lives in [examples/gin](./examples/gin/). It is a separate Go module, so gin stays out of this module's dependencies.

### 7. Default Values

A `default` tag gives a header, query or body field a value for when the request leaves it out. Slice defaults list their elements separated by commas. Defaults convert with the same rules as request values, so `time.Time`, `uuid.UUID` and other `encoding.TextUnmarshaler` types work.

```go
type ListUsersRequest struct {
    Header struct {
        Language string `goReq:"Accept-Language" default:"nl"`
    } `goReq:"header"`
    Query struct {
        Limit int      `goReq:"limit" default:"20" validate:"max=100"`
        Sort  []string `goReq:"sort" default:"-created,name"`
    } `goReq:"query"`
    Body struct {
        Locale string `json:"locale" default:"nl-NL"`
    } `goReq:"body,omitempty"`
}
```

Defaults can also be configured per `Binder` and request type with `DefaultsFor`, e.g. from deployment settings:

```go
binder, err := reqbind.New(reqbind.Config{
    Defaults: []reqbind.TypeDefaults{
        reqbind.DefaultsFor(func(r *ListUsersRequest) {
            r.Query.Limit = settings.PageSize
            r.Query.Sort = slices.Clone(settings.Sort) // never share slices or maps between requests
        }),
    },
})
```

**Precedence:** a request value wins over a configured default, which wins over a `default` tag. Bind applies the tag defaults, then the configured function, then decodes the request into the result, so validation sees the defaults.

Rules:

- A key sent without a value (`?limit=`) is a violation with `Tag: "empty"`; it does not fall back to the default.
- A body member left out keeps its default. With `goReq:"body,omitempty"`, an empty body binds as the defaults, the same as `{}`.
- These are server errors, returned by every `Bind` with the type: a default that does not convert (`default:"abc"` on an `int`); a default on a pointer field, on a field reached through a pointer (other than a pointer body container), on a path parameter, on a container field, outside a header, query or body part, inside slice, array or map elements, or on an unexported field.
- `New` fails when a `Config.Defaults` entry has no function. When a type is configured twice, the last entry is used.

## Validation

Go-Reqbind integrates with [go-playground/validator](https://github.com/go-playground/validator) for validation. Use the `validate` tag on struct fields. `New` builds the validator once, with `validator.WithRequiredStructEnabled()`.

Rules run on the whole target struct, but only when binding produced no violation: while any path, query, header or body value failed to convert, rules are not run.

### Common Validation Tags

- `required` - Field must be present and not empty
- `email` - Must be a valid email address
- `min=3` - Minimum length/value
- `max=100` - Maximum length/value
- `numeric` - Must be numeric
- `uuid` - Must be a valid UUID
- `oneof=value1 value2` - Must be one of the specified values
- `omitempty` - Validate only if field is not empty
- `dive` - Validate nested structs/slices

### Validation Error Response

Violations are returned as a slice of `ValidationError`:

```go
type ValidationError struct {
    Detail string `json:"detail"`
    Source struct {
        Pointer   string `json:"pointer,omitempty"`   // body: RFC 6901 JSON pointer, e.g. /data/attributes/sizeBytes
        Parameter string `json:"parameter,omitempty"` // query or path: the name as the client sent it, e.g. page[number]
        Header    string `json:"header,omitempty"`    // header: the goReq name, e.g. X-User-Id
    } `json:"source,omitempty"`

    Tag   string `json:"tag,omitempty"`   // the failing rule, see below
    Param string `json:"param,omitempty"` // the rule's parameter, e.g. "notify re-verify" for oneof=notify re-verify
    Field string `json:"field,omitempty"` // the request name of the failing field (leaf only)
}
```

`Tag`, `Param` and `Field` are `omitempty`, so a consumer that only knows `{detail, source}` keeps working. One `Source` member is set, chosen by the container.

**`Tag` values:**

| Tag | Meaning |
|---|---|
| a validator tag (`required`, `oneof`, `min`, …) | A validation rule failed. For an alias, the alias name. |
| `type` | A value does not convert to its field's type: a body member of the wrong JSON type, or a path, query or header value that does not parse (`abc` for an `int`, an empty `?page=` for an `int`, a bad uuid, …). |
| `unknown` | A body member no field accepts (`Config.DisallowUnknownFields`), or a query key that names nothing bindable (`BindOptions.DisallowUnknownQuery`). |
| `malformed` | A query key that does not parse, e.g. `filter[]` or `filter[a`. `Field` is empty. |

**`Field`** is the request name of the deepest struct field: the json name in the body, the goReq name for path, query and header (an untagged header field uses its Go name; an untagged path or query field uses its Go name with the first letter lower-cased). A failing slice element, map key or map value is named after the collection that holds it (e.g. `labels`); key and value failures are told apart by `Tag`. A failure on the body container itself has an empty `Field` and the root pointer `""`. `Source` always carries the full location.

**`Source.Parameter`** for a query violation is the key as the client sent it (`page[number]`, `filter[entityId]`), even when its case differs from the Go field. Parts of the path the client did not send keep their canonical name.

**`Detail`** is a sentence a client developer can act on. It starts with where the problem is, using the same name as `Source`, and says what is expected:

| Violation | Default `Detail` |
|---|---|
| `required` | ``parameter `filter[status]` is required`` |
| `oneof=active inactive` | ``parameter `filter[status]` must be one of `active`, `inactive` `` |
| `min=1` on a number | ``parameter `page[number]` must be at least 1`` |
| `min=3` on a string | ``member `/name` must be at least 3 characters long`` |
| `min=1` on a slice or map | ``member `/items` must contain at least 1 item`` |
| `email`, `uuid`, `url`, `iso4217`, … | ``header `X-Request-Id` must be a valid UUID`` |
| `type` | ``parameter `page` must be an integer``, ``member `/items` must be an array`` |
| `empty` | ``parameter `page` has no value`` |
| `unknown` | ``parameter `foo` is not supported`` |
| `malformed` | ``parameter `filter[` is malformed`` |
| any other rule, including custom ones | ``member `/count` fails the `is-even` rule`` |

The location is ``parameter `…` `` for the query, ``path parameter `…` `` , ``header `…` ``, ``member `/json/pointer` `` for the body, and `the request body` for the body itself. The text never contains the value the client sent, since that may be personal data.

Set `Config.DetailFunc` to write your own text, for example in another language or with your own wording for a custom rule. It receives the fully populated `ValidationError`, with `Detail` holding the default text, so it can fall back to that:

```go
binder, err := reqbind.New(reqbind.Config{
    DetailFunc: func(e reqbind.ValidationError) string {
        switch e.Tag {
        case "bsn":
            return e.Field + " is not a valid BSN"
        default:
            return e.Detail // keep the default text
        }
    },
})
```

#### Example: Handling Validation Errors

```go
violations, err := binder.Bind(r, req, nil)
if err != nil {
    // Unreadable body or server bug, see Error Handling
    return
}

for _, ve := range violations {
    fmt.Printf("%s at %s%s%s: %s\n", ve.Tag, ve.Source.Pointer, ve.Source.Parameter, ve.Source.Header, ve.Detail)
}
```

Examples, serialised:

```json
{"detail":"member `/count` must be an integer","source":{"pointer":"/count"},"tag":"type","field":"count"}
{"detail":"parameter `page[number]` must be at least 1","source":{"parameter":"page[number]"},"tag":"min","param":"1","field":"number"}
```

### Custom Validations

Register custom validation functions once, when the binder is built:

```go
// Define custom validation function
func isEven(fl validator.FieldLevel) bool {
    if num, ok := fl.Field().Interface().(int); ok {
        return num%2 == 0
    }
    return false
}

// Use in request struct
type MyRequest struct {
    Body struct {
        Age int `json:"age" validate:"is-even"`
    } `goReq:"body"`
}

binder, err := reqbind.New(reqbind.Config{
    CustomValidations: map[string]validator.Func{
        "is-even": isEven,
    },
    // For anything else the validator supports: struct-level validations, aliases, …
    RegisterValidator: func(v *validator.Validate) error {
        v.RegisterAlias("short", "max=3")
        return nil
    },
})
```

`New` registers its field-name function first, then `CustomValidations`, then calls `RegisterValidator`, so the hook can override earlier registrations. A failing registration makes `New` return an error. A `validate` tag that is not registered at all makes `Bind` return a server-fault error carrying the validator's message (`Undefined validation function '…' on field '…'`), on every call with that type, instead of panicking.

### Example: Validation with Nested Slices

```go
type MyRequest struct {
    Body struct {
        Users []struct {
            Profiles []struct {
                Name string `json:"name" validate:"required,min=4"`
            } `json:"profiles" validate:"required,dive"`
        } `json:"users" validate:"required,dive"`
    } `goReq:"body"`
}

// Request Body:
// {
//   "users": [
//     {
//       "profiles": [
//         {"name": "John Doe"},
//         {"name": "Bob"}  // fails min=4 at /users/0/profiles/1/name
//       ]
//     }
//   ]
// }
```

Rule-failure pointers include slice indexes and map keys, escaped per RFC 6901 (`~` → `~0`, `/` → `~1`), so a failure under the map key `a/b` points at `/m/a~1b`. Query names use bracket notation without escaping.

## API Reference

### `New(cfg Config) (*Binder, error)`

Builds a `Binder` with a single validator. Build one per process (or per configuration) and reuse it: the validator caches struct metadata per type.

```go
type Config struct {
    // CustomValidations maps validation tags to their functions.
    CustomValidations map[string]validator.Func

    // RegisterValidator is called by New with the binder's validator, for struct-level
    // validations, aliases or anything else. A non-nil error makes New fail with it.
    RegisterValidator func(*validator.Validate) error

    // DetailFunc builds the Detail of every violation. Nil keeps the default text.
    DetailFunc func(ValidationError) string

    // MaxBodyBytes caps the request body; a larger body gives ErrBodyTooLarge. 0 = no limit.
    MaxBodyBytes int64

    // DisallowUnknownFields makes a body member no field accepts a violation with Tag "unknown".
    DisallowUnknownFields bool

    // Defaults sets the defaults of request types for this Binder; build each entry with
    // DefaultsFor. They win over default tags and lose to request values.
    Defaults []TypeDefaults
}
```

`DefaultsFor[T any](set func(*T)) TypeDefaults` configures the defaults of request type `T`; see [Default Values](#7-default-values).

### `(*Binder).Bind(r *http.Request, target any, opts *BindOptions) ([]ValidationError, error)`

Decodes `r` into `target`, which must be a pointer to a struct, and validates the result. **`Bind` is safe for concurrent use**: one `Binder` can serve every request, and all per-request state lives in the call. A nil `opts` means all defaults. See [Error Handling](#error-handling) for the return values.

```go
type BindOptions struct {
    // PathParam returns the named path parameter, e.g. gin's ctx.Param or r.PathValue.
    // It takes precedence over URLTemplate.
    PathParam func(name string) string

    // URLTemplate (e.g. "/users/:id") extracts path parameters from r.URL.Path when
    // PathParam is nil. Matched as a prefix, see Known Limits.
    URLTemplate string

    // RestoreBody puts the bytes Bind read back on r.Body.
    RestoreBody bool

    // EmptyBodyIsZero binds an empty body as the zero value and still validates it,
    // instead of returning ErrEmptyBody.
    EmptyBodyIsZero bool

    // DisallowUnknownQuery reports a query key that names nothing bindable as a
    // violation with Tag "unknown", instead of ignoring it.
    DisallowUnknownQuery bool
}
```

### Sentinel errors

| Error | Meaning |
|---|---|
| `ErrEmptyBody` | A body container is bound but the body is empty or whitespace only (or `r.Body` is nil). |
| `ErrInvalidJSON` | The body is not one well-formed JSON value: a syntax error, a truncated document, or data after the first value. |
| `ErrBodyTooLarge` | The body is larger than `Config.MaxBodyBytes`. |

Each wraps its cause, so test with `errors.Is`; `errors.As` still finds the underlying `*json.SyntaxError` or `*http.MaxBytesError`.

### Deprecated entry points

The v0.1.0 API keeps its signatures and still works, as thin wrappers over a throwaway binder, but it builds a new validator on every call. Migrate to `New` and `Bind`.

| Deprecated | Replacement |
|---|---|
| `UnmarshalAndValidate(request http.Request, target any, options *Options) ([]ValidationError, error)` | `New(Config{CustomValidations: …})` once, then `binder.Bind(r, target, &BindOptions{URLTemplate: …})` |
| `Unmarshal(request http.Request, target any, urlTemplate string) error` | `Bind`. `Unmarshal` does not validate; it returns the first binding violation as an error carrying its `Detail`. |
| `Options{URLTemplate, CustomValidations}` | `Config` and `BindOptions` |
| `NewCustomValidator`, `CustomValidator.Validate` | `New` and `Bind` |
| `ErrMalformedQueryString`, `ErrEmptyQueryParam` | No longer returned: a malformed query key is a violation with `Tag: "malformed"`. |

## Field Name Resolution

**Query parameters.** A key, or an inner key, matches the exported field whose `goReq` tag equals it, or whose Go name equals it with the first letter upper-cased (`page` → `Page`, `firstName` → `FirstName`). A field tagged `goReq:"-"` and an unexported field are never bound. A target has at most one `goReq:"query"` field; nested structs inside it bind bracket keys such as `filter[status]`. A second query field makes `Bind` return an error.

For example:
- Query param `name` matches field `Name` or a field with tag `goReq:"name"`
- Query param `filter[user][email]` matches the nested struct `Filter.User.Email`, or the same path through fields tagged `goReq:"filter"`, `goReq:"user"` and `goReq:"email"`

**Headers and path parameters** are matched by the `goReq` tag. Without a tag, a header field uses its Go name (`Accept`), matched case-insensitively, and a path field uses its Go name with the first letter lower-cased (`CompanyID` → `:companyID`). A field tagged `goReq:"-"` and an unexported field are never bound.

**Body members** follow `encoding/json` rules (the `json` tag, then a case-insensitive match on the Go name).

**Reported names.** Violations use request names: the json name in the body, the `goReq` name for headers and path parameters, and for query parameters the key as the client sent it. The validator's own field name (`FieldError.Field()`) prefers the `goReq` tag, then the `json` tag, then the Go name.

## Supported Types

### Path, query and header values

A value from the path, the query string or a header can be bound to:

- `string`
- `bool` (`strconv.ParseBool`: `true`, `false`, `1`, `0`, `t`, `f`, …)
- `int`, `int8`, `int16`, `int32`, `int64` (base 10; overflow is a type error)
- `uint`, `uint8`, `uint16`, `uint32`, `uint64` (base 10; overflow is a type error)
- `float32`, `float64`
- any type whose pointer implements `encoding.TextUnmarshaler` (`uuid.UUID`, `time.Time`, custom enums). This is checked first, so a named string or int type with its own `UnmarshalText` keeps its checks.
- a pointer `*T` to any of these (allocated only when a value is bound)
- named types of these kinds (`type Status string`)

An empty query value is a violation with `Tag: "empty"` for every field type. An empty header value is converted like any other, so it is a type error on an `int` field and binds `""` on a `string` field.

On top of that:

| Source | Also supports |
|---|---|
| Query | `[]T`, including named slice types (comma-separated values, repeated keys appended in order, each element converted); `map[string]T` and `map[string]any`, including named string key types; nested structs and pointers to structs; a top-level `map[string]T` query container binds every key |
| Header | `[]T` (one element per header value) |
| Path | scalars only |

A value that does not convert is a violation with `Tag: "type"`, and the field is left untouched. A field whose type cannot be bound (e.g. a `chan`, a `[]Struct` query leaf, a non-string map key) is a server error, never a panic.

### Request Body

- Any type supported by `encoding/json`. The body container must be a struct or a pointer to a struct.

## Error Handling

`Bind` returns `([]ValidationError, error)`. The rule is:

> **A `nil` error with violations means the client is at fault. A sentinel (`ErrEmptyBody`, `ErrInvalidJSON`, `ErrBodyTooLarge`) means the body is unreadable. Any other error is a bug on the server side.**

| Result | Cause | Typical response |
|---|---|---|
| `violations, nil` | Rule failures; path, query or header values that do not convert; query keys without a value; a wrong-typed body member; malformed query keys; unknown query keys or body members when disallowed | `400` / `422` with the violations |
| `nil, ErrEmptyBody` / `ErrInvalidJSON` / `ErrBodyTooLarge` | The body cannot be read as one JSON value | `400` (or `413` for `ErrBodyTooLarge`) |
| `nil, any other error` | `r` is nil; `target` is not a pointer to a struct; a field type that cannot be bound; a body container that is not a struct; a path parameter the route does not supply; a path container with neither `PathParam` nor `URLTemplate`; a `validate` tag that was never registered; an invalid `default` tag; a body read failure other than the size limit | `500`, and fix the code |
| `nil, nil` | Bound and valid | — |

Violations are collected across all containers in struct-field order (query keys in sorted order), so one response can hold a header, a path and a query violation together. A body yields at most one decode violation (see [Known Limits](#known-limits)). Rules only run when no value failed to convert.

## Known Limits

- **Body type-error pointers** come from `encoding/json`, so they depend on the Go version you build with. Up to Go 1.26 (or with `GOEXPERIMENT=nojsonv2`), `encoding/json` omits slice indexes and stops at map boundaries: `{"data":[{"attributes":{"sizeBytes":"x"}}]}` gives `/data/attributes/sizeBytes`, and `{"m":{"k":{"n":"x"}}}` gives `/m`. From Go 1.27 the same inputs give `/data/0/attributes/sizeBytes` and `/m/k/n`; the pointer still stops at a map when a key containing `.` can be read more than one way. Pointers for rule failures and for unknown members (`Config.DisallowUnknownFields`) **always** include indexes and map keys, e.g. `/items/1/name`.
- **One body decode violation.** `encoding/json` stops at the first wrong-typed (or unknown) member, so only that one is reported. Trailing data after the JSON value wins over it, as `ErrInvalidJSON`.
- **Unparseable query pairs are dropped silently.** `net/url` drops pairs it cannot parse (bad `%` escapes, `;` separators) before Go-Reqbind sees them, so they are never reported.
- **A path parameter can never bind as an empty string.** An empty value is treated as missing, which is a server error.
- **A `[]Struct` query leaf is unsupported** and is a server error.
- **No defaults inside slice, array or map elements.** `encoding/json` creates body elements itself, so a `default` tag there could not be applied and is a server error.
- **`URLTemplate` matches as a prefix.** `/items/1/extra` matches `/items/:id` and binds `id=1`; segments after the template are ignored. Use `PathParam` with your router's lookup when you need exact matching.

## Examples

For complete, runnable examples covering all features, see the [examples/](./examples/) directory.

## Changelog

See [CHANGELOG.md](./CHANGELOG.md).

## Contributing

Contributions are welcome! Here's how you can contribute:

1. Fork the repository
2. Create a new branch (`git checkout -b feature/improvement`)
3. Make your changes
4. Commit your changes (`git commit -am 'Add new feature'`)
5. Push to the branch (`git push origin feature/improvement`)
6. Create a Pull Request

Please make sure to:

- Follow the existing code style
- Add tests if applicable
- Update documentation as needed
- Include a clear description of your changes in the PR

## License

This project is licensed under the [Apache License 2.0](./LICENSE).

## Acknowledgments

- Built on top of [go-playground/validator](https://github.com/go-playground/validator)
- Uses [golang.org/x/text](https://pkg.go.dev/golang.org/x/text) for text processing
