# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [v0.2.0] - Unreleased

This release adds a long-lived `Binder` with a typed, addressable error contract. The v0.1.0
entry points keep their signatures as deprecated wrappers, but several behaviours change; read
**Changed** before upgrading.

### Added

- `New(Config) (*Binder, error)` builds one validator (with `WithRequiredStructEnabled`) per
  binder, and `(*Binder).Bind(*http.Request, any, *BindOptions) ([]ValidationError, error)`
  reuses it for every request. `Bind` is safe for concurrent use.
- `Config`: `CustomValidations`, `RegisterValidator` (access to the validator for struct-level
  validations and aliases), `DetailFunc`, `MaxBodyBytes` and `DisallowUnknownFields`.
- `BindOptions`: `PathParam` (e.g. gin's `ctx.Param`, takes precedence over `URLTemplate`),
  `URLTemplate`, `RestoreBody`, `EmptyBodyIsZero` and `DisallowUnknownQuery`.
- `ValidationError` gains `Tag`, `Param` and `Field` (JSON `tag`, `param`, `field`, all
  `omitempty`, so the `{detail, source}` shape is unchanged when they are empty). `Tag` is the
  validator tag, `type` for a value that does not convert, `unknown` for an unknown query key or
  body member, and `malformed` for a query key that does not parse. `Field` is the request name.
- Sentinel errors `ErrEmptyBody`, `ErrInvalidJSON` and `ErrBodyTooLarge` for unreadable bodies,
  wrapped with `%w` around their cause.
- The error contract: a `nil` error with violations means the client is at fault; a sentinel
  means the body is unreadable; any other error is a bug on the server side.
- Path, query and header values bind to every `string`, `bool`, `int*`, `uint*` and `float*`
  kind (with overflow checks), to any `encoding.TextUnmarshaler` (`uuid.UUID`, `time.Time`,
  custom enums), to `*T` of these, and to named types of these kinds. Headers bind `[]T`.
- Query keys and inner keys accept letters, digits, `_` and `-` (`filter[entity_id]`,
  `filter[v2]`, `filter[entity-id]`).
- A body container may be a pointer to a struct; `goReq:"body,omitempty"` accepts an empty body
  as the zero value.
- A `CHANGELOG.md`, a gin example (`examples/gin`, a separate module so the library does not
  depend on gin), and a test that binds a JSON:API document and asserts
  `/data/attributes/<member>` pointers.
- Default values: a `default:"…"` tag on header, query and body fields (slices as
  comma-separated elements, converted like request values), and `Config.Defaults` with
  `DefaultsFor[T](func(*T))` to configure them per `Binder` and request type. A request value wins
  over a configured default, which wins over a tag. An invalid `default` tag (one that does not
  convert, or on a pointer, path or otherwise unappliable field) is a server error.
- A query key sent without a value (`?page=`, `?page`, `?filter[status]=`) is a violation with
  `Tag: "empty"`, for every field type.

### Changed

- **The default `Detail` text is a readable sentence** instead of the validator's
  `Key: '…' Error:Field validation for '…' failed on the '…' tag`. It names the location as the
  client sent it and says what is expected, e.g. ``parameter `page` must be at least 1``,
  ``member `/name` must be at least 3 characters long`` or ``header `X-Count` must be an
  integer``. Common built-in rules have their own text; other rules, including custom ones, give
  ``… fails the `rule` rule``. The text never contains the value the client sent. Callers that
  compare `Detail` should compare `Tag` and `Source` instead, or set `Config.DetailFunc`, which
  still receives the default text in `Detail`. `Unmarshal` returns the new text as its error.
- **Query `Source.Parameter` is now the key as the client sent it**, resolved through goReq
  tags, instead of Go field names: `Filter[User][Name]` is now `filter[user][name]`, and
  `Filter[User][Profile][FirstName]` is now `filter[user][profile][firstName]`.
- **`UnmarshalAndValidate` returns a wrong-typed body member as a violation** (`Tag: "type"`,
  with its pointer) and a `nil` error, instead of the raw `encoding/json` error. Undecodable
  bodies return the wrapped sentinels. `Unmarshal` returns the violation's `Detail` as an error.
- **`goReq:"body,omitempty"` containers are now decoded.** In v0.1.0 the tag was matched
  exactly, so such a container was never filled.
- **A scalar header receives all its values joined with `,`.** A duplicated `X-Count` header is
  now a type error; v0.1.0 used the first value. A `[]T` header converts each value, with no
  comma splitting.
- **An empty query value is a violation with `Tag: "empty"`** for every field type: `?page=`
  for an `int`, but also `?name=` for a `string`, `?ids=` for a slice and `?filter[k]=` for a
  map entry, which v0.1.0 bound as `""`, nil or an empty entry.
- **A body is decoded over the container's current value**, like `json.Unmarshal`, so members
  the body leaves out keep their defaults. A non-nil pointer body container keeps the members the
  body does not send, where it was replaced as a whole before.
- **Violations are collected across header, path, query and body**, in struct-field order,
  instead of returning on the first failing body. Validation rules are skipped while any
  conversion failure exists.
- **A path parameter the route does not supply, including an empty value or segment, is a
  server error** instead of being skipped. A path container with neither `PathParam` nor
  `URLTemplate` is a server error.
- **Unknown query keys are ignored** (e.g. `?_=123`) unless `BindOptions.DisallowUnknownQuery` is
  set. Malformed keys are always a violation with `Tag: "malformed"`, never a plain error.
- **A target may have only one `goReq:"query"` field.** Group query parameters in nested
  structs inside it; a second query field makes `Bind` return an error.
- **Header and path fields bind without a `goReq` tag.** An untagged header field matches the
  header named after its Go name (case-insensitively, `Accept` → `Accept`); an untagged path field
  matches the parameter named after its Go name with the first letter lower-cased
  (`CompanyID` → `:companyID`), like query fields. `goReq:"-"` still skips the field. An untagged
  path field the route does not supply is now a server error.
- **A `goReq:"-"` query field is fully skipped**; it can no longer be bound through its Go name.
- The source of a violation (`Pointer`, `Parameter` or `Header`) is decided only by the
  top-level container's `goReq` tag.
- The validator's field-name function prefers the goReq name, then the json name, then the Go
  name, so `FieldError.Field()` reports request names.
- **A repeated query key on a slice field binds every value** (`?ids=1&ids=2` → `[1 2]`), where
  v0.1.0 kept only the first; a bad element in a later value is now a `type` violation.
- `New` (and so `UnmarshalAndValidate`) reports a bad custom validation registration before
  decoding the request.
- A nil `*http.Request` returns an error instead of panicking. With a nil `r.URL` a query
  container binds nothing and a `URLTemplate` path container is a server error.
- Examples live in one directory per example and use `New` and `Bind`; CI vets, lints and
  tests `./...` including the examples.

### Deprecated

- `UnmarshalAndValidate`, `Unmarshal` and `Options`: use `New` with `Config`, and `Bind` with
  `BindOptions`. They keep their signatures and delegate to a throwaway binder, which builds a
  new validator on every call.
- `NewCustomValidator` and `CustomValidator.Validate`: use `New` and `Bind`.
- `ErrMalformedQueryString` and `ErrEmptyQueryParam`: no longer returned; a malformed query key
  is a violation with `Tag: "malformed"`.

### Fixed

- Panics on validation failures inside `map[string]Struct`, `map[string]*Struct`,
  `[][]Struct` and other nested shapes; these now report the full location.
- Panic on a `bool` query field, and on a query container when the request has no URL.
- Unknown query keys failed the whole request.
- Query inner keys accepted letters only.
- Path and header `int` values that failed `Atoi`, and query floats that failed `ParseFloat`,
  were dropped silently; they are now violations with `Tag: "type"`.
- JSON pointers are escaped per RFC 6901 (`~` → `~0`, `/` → `~1`) and built token by token, so
  map keys containing `.`, `[`, `]`, `/` or `~` produce correct pointers (key `a/b` →
  `/m/a~1b`).
- Source misclassification: a query field named `bodyType` or a header `X-Path-Id` was reported
  as a body or path error because the source was found by substring.
- Named slice types and named string map keys can be bound.
- A top-level `map[string]T` query container binds every key.
- The `examples` directory did not build; each example is now its own package.
- A `validate` tag that was never registered made the call panic; `Bind` and
  `UnmarshalAndValidate` now return a server-fault error with the validator's message, on every
  call with that type.
- A repeated query key on a slice field bound only its first value; every value is now
  comma-split and appended in order (`?ids=1,2&ids=3` → `[1 2 3]`). A scalar field still
  receives all values joined with `,`.

### Known limits

- Built with Go 1.26 or earlier (or `GOEXPERIMENT=nojsonv2`), a body type-error pointer has no
  slice indexes and stops at maps (`{"data":[{"attributes":{"sizeBytes":"x"}}]}` →
  `/data/attributes/sizeBytes`, `{"m":{"k":{"n":"x"}}}` → `/m`). From Go 1.27 it includes them
  (`/data/0/attributes/sizeBytes`, `/m/k/n`), except at a map key containing `.` that leaves more
  than one reading. Unknown-member and rule-failure pointers always include indexes.
- Only the first body type error is reported, because `encoding/json` stops there.
- `net/url` silently drops query pairs it cannot parse, so these are never reported.
- A path parameter can never bind as an empty string.
- A `[]Struct` query leaf is unsupported (server error).
- `URLTemplate` matches as a prefix: `/items/1/extra` matches `/items/:id`.

## [v0.1.0] - 2026-02-17

### Added

- Initial release: `UnmarshalAndValidate`, `Unmarshal` and `CustomValidator`, binding headers,
  query parameters, path parameters and JSON bodies through `goReq` struct tags, validated with
  go-playground/validator.

[v0.2.0]: https://github.com/companyinfo/go-reqbind/compare/v0.1.0...HEAD
[v0.1.0]: https://github.com/companyinfo/go-reqbind/releases/tag/v0.1.0
