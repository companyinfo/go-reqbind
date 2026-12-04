# Go-Reqbind Examples

This directory contains practical examples demonstrating how to use Go-Reqbind in various scenarios. Every example builds one `Binder` with `reqbind.New` and binds with `binder.Bind`.

## Examples

### 1. Simple Example (`simple/main.go`)
Basic usage with a POST request containing a JSON body. Shows how to:
- Define a request struct with body fields
- Build a binder and bind and validate a request
- Handle validation errors

**Run:**
```bash
go run ./examples/simple
```

### 2. Query Parameters Example (`queryparams/main.go`)
Demonstrates complex nested query parameters with:
- Nested structures using bracket notation
- Arrays in query parameters
- Validation of nested fields
- Pagination parameters

**Run:**
```bash
go run ./examples/queryparams
```

### 3. Headers Example (`headers/main.go`)
Shows how to extract and validate HTTP headers:
- Required headers with validation
- Multiple header values (slices)
- Case-insensitive header matching

**Run:**
```bash
go run ./examples/headers
```

### 4. Path Parameters Example (`pathparams/main.go`)
Demonstrates extracting path parameters using `BindOptions.URLTemplate` (see the gin example for `BindOptions.PathParam`):
- URL template definition
- Path parameter extraction
- Path parameter validation

**Run:**
```bash
go run ./examples/pathparams
```

### 5. Body Example (`body/main.go`)
Complex nested JSON body parsing:
- Deeply nested structures
- Optional fields
- Field-level validation

**Run:**
```bash
go run ./examples/body
```

### 6. Complete Example (`complete/main.go`)
Comprehensive example using all request parts:
- Headers
- Path parameters
- Query parameters
- Request body
- All together with validation

**Run:**
```bash
go run ./examples/complete
```

### 7. Custom Validation Example (`customvalidation/main.go`)
Shows how to create and use custom validation functions:
- Registering custom validators in `reqbind.Config`
- Using custom validation tags
- Implementing validation logic

**Run:**
```bash
go run ./examples/customvalidation
```

### 8. gin Example (`gin/main.go`)
Shows `Bind` inside a gin handler:
- Passing `ctx.Request` and `ctx.Param` (`BindOptions.PathParam`)
- Telling client violations, unreadable bodies and server errors apart

This example is a **separate Go module** (`examples/gin/go.mod`, with a `replace` to the library), so the library does not depend on gin. It is not part of `go test ./...` in the repository root.

**Run:**
```bash
cd examples/gin && go run .
```

## Notes

- All run commands except the gin one assume you are in the **project root** directory.
- All examples use `httptest.NewRequest` to simulate HTTP requests.
- Examples demonstrate both successful and validation error scenarios.
- Each example is self-contained and can be run independently.
- Modify the examples to match your specific use cases.
