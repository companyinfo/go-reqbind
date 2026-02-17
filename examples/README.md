# Go-Reqbind Examples

This directory contains practical examples demonstrating how to use Go-Reqbind in various scenarios.

## Examples

### 1. Simple Example (`simple_example.go`)
Basic usage with a POST request containing a JSON body. Shows how to:
- Define a request struct with body fields
- Unmarshal and validate a request
- Handle validation errors

**Run:**
```bash
go run ./examples/simple_example.go
```

### 2. Query Parameters Example (`query_params_example.go`)
Demonstrates complex nested query parameters with:
- Nested structures using bracket notation
- Arrays in query parameters
- Validation of nested fields
- Pagination parameters

**Run:**
```bash
go run ./examples/query_params_example.go
```

### 3. Headers Example (`headers_example.go`)
Shows how to extract and validate HTTP headers:
- Required headers with validation
- Multiple header values (slices)
- Case-insensitive header matching

**Run:**
```bash
go run ./examples/headers_example.go
```

### 4. Path Parameters Example (`path_params_example.go`)
Demonstrates extracting path parameters using URL templates:
- URL template definition
- Path parameter extraction
- Path parameter validation

**Run:**
```bash
go run ./examples/path_params_example.go
```

### 5. Body Example (`body_example.go`)
Complex nested JSON body parsing:
- Deeply nested structures
- Optional fields
- Field-level validation

**Run:**
```bash
go run ./examples/body_example.go
```

### 6. Complete Example (`complete_example.go`)
Comprehensive example using all request parts:
- Headers
- Path parameters
- Query parameters
- Request body
- All together with validation

**Run:**
```bash
go run ./examples/complete_example.go
```

### 7. Custom Validation Example (`custom_validation_example.go`)
Shows how to create and use custom validation functions:
- Registering custom validators
- Using custom validation tags
- Implementing validation logic

**Run:**
```bash
go run ./examples/custom_validation_example.go
```

## Notes

- All run commands assume you are in the **project root** directory.
- All examples use `httptest.NewRequest` to simulate HTTP requests.
- Examples demonstrate both successful and validation error scenarios.
- Each example is self-contained and can be run independently.
- Modify the examples to match your specific use cases.
