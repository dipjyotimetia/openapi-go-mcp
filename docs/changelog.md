# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) starting with the v1.0.0 release.

## [Unreleased]

### Changed

- **Batch mode follows the input form, not the match count.** A directory, glob or comma-separated `-spec` always runs in batch mode (output under `<out>/<slug>mcp/`, `-package`/`-emit-v3` rejected), even when it matches a single spec, so adding a spec no longer changes the output layout. Name a single file explicitly to keep the single-spec layout.
- **CLI exit codes:** unknown or malformed flags exit 1 (`exitUsage`) instead of 2; stray positional arguments (e.g. an unquoted shell glob) are rejected with a hint.
- **`-emit-v3` honours `-force`** and no longer overwrites an existing file without it.
- **`-openai-compat` closes free-form maps** (`additionalProperties`/`patternProperties`) with `additionalProperties: false` and a "free-form map" description note, as strict mode requires.
- **readOnly properties are dropped from input schemas** and writeOnly properties from output schemas (including `required`).
- **Upstream timeouts return 504 `upstream_timeout`** and cancellations 499 `request_canceled`, instead of a generic 502.
- **Form bodies send arrays as repeated keys** (OpenAPI's `explode: true` default) and reject non-object bodies; a name supplied as both a query and a header parameter is rejected; extra properties never overwrite existing tool properties. New `runtime.SplitExtraProperties`; generated handlers use it instead of mutating arguments.
- **304 Not Modified is a successful result**, not an error.
- **Structured content matches the advertised output schema:** a 2xx status the output schema doesn't describe, malformed JSON, and text/SSE bodies under a JSON-declared response are surfaced as text only (new `runtime.NewToolResultFromHTTPFor`).
- **CI:** `go mod tidy` check, Windows/macOS unit tests, drift check catches untracked generated files, e2e tests re-run against regenerated examples, and `make smoke-all` runs on both MCP backends.
- **Dependencies updated:** `modelcontextprotocol/go-sdk` v1.9.0, `mark3labs/mcp-go` v1.7.0, `oapi-codegen/runtime` v1.9.1, plus indirect `go-openapi/jsonpointer` and `golang.org/x/*` bumps. Proxy scaffold SDK pins follow (go-sdk v1.9.0, mcp-go v1.7.0).
- **Example clients regenerated with oapi-codegen v2.9.0**; CI's examples drift check now pins v2.9.0.
- **golangci-lint pinned to v2.15.0** in the Makefile and CI. CI now also tests on Go 1.27.x; the `go 1.26` minimum in `go.mod` is unchanged.
- **LICENSE is the standard Apache License 2.0 text**, so GitHub's license detector can identify it. The copyright holder and year are unchanged.
- **README** shows a generated spec-to-tool example and links the project write-up.

### Added

- **Stable `x-mcp-tool-name` overrides.** Operations can publish validated, portable MCP tool names independent of `operationId`; invalid or duplicate names stop generation.
- **SSE final event logs.** Successful `text/event-stream` responses are surfaced as ordered structured events after the bounded upstream response completes, consistently across both SDK adapters.
- **Repeated multipart binary fields.** Arrays of `format: binary` items now emit one multipart part per base64 value, including nested-object arrays.

### Fixed

- **Security: a spec loaded from a URL can no longer `$ref` local files** or other origins; `$ref` fetches go through the configured HTTP client, size cap and timeout. The input validator also refuses external `$ref`s and no longer leaks the server's working directory in errors.
- **Proxy-mode numbers no longer use exponent notation** (`10000000`, not `1e+07`) in path/query/header/cookie parameters and form fields.
- **Integer precision is preserved:** both adapters decode tool arguments as `json.Number`, so IDs above 2^53 reach the upstream intact; `arguments: null` is treated as `{}`.
- **Generated names match oapi-codegen v2 exactly** for operationIds with `/` or other non-separator characters, non-ASCII letters or a leading digit, for operations without an operationId, and for parameter enum and component type names.
- **Escaping:** backticks (and CR/BOM) in schema text, parameter names containing quotes or backslashes, and multi-line titles/paths no longer break generated code; path parameters named after Go built-ins or colliding after sanitisation get valid, distinct variable names.
- **JSON Schema conversion:** `nullable: true` without `type` (or on composed schemas) no longer yields a null-only schema; same-named local and external schemas no longer collide in `$defs`, and `$defs` naming is deterministic; sub-path `$ref`s get safe names and escaped pointers; anonymous recursive schemas no longer overflow the stack; `-openai-compat` no longer corrupts properties named `properties` or rewrites `default`/`enum` values.
- **OpenAPI 3.1 keywords are carried through** (`const`, `examples`, `prefixItems`, `patternProperties`, `if`/`then`/`else`, `contentEncoding`/`contentMediaType`, boolean schemas); `-openai-compat` lowers `const` to a single-value enum.
- **Multipart bodies that `$ref` a component keep base64 file handling**, and 3.1 `contentMediaType`/`contentEncoding` file fields are detected.
- **`application/json; charset=utf-8`** (media types with parameters) is treated as JSON.
- **`-emit-v3` output is self-contained** (external refs inlined), prunes non-JSON content from `$ref`'d/component responses, callbacks and webhooks, and creates parent directories.
- **Generated files are written atomically** (temp file + rename), so a failed write never truncates existing output.
- **Spec discovery:** directory walks and globs skip non-spec YAML/JSON (oapi-codegen configs, `$ref` fragments); a literal `[` in a filename is not treated as a glob; `HTTPS://` URLs are recognised; Windows paths resolve `$ref`s correctly; single-spec mode accepts filenames like `123-api.yaml`.
- **SIGTERM** is handled alongside SIGINT and cancels in-flight spec loads.
- **Adapters behave the same** on unusable input schemas (published as `{"type":"object"}`, calls return an IsError result instead of go-sdk panicking) and on handlers returning `(nil, nil)` (empty success).
- **Path parameter types match the oapi-codegen client** ([#32](https://github.com/dipjyotimetia/openapi-go-mcp/issues/32)). Companion code declared every non-primitive path parameter as `string` (or its primitive), so the call to the typed client failed to compile. Inline enums now use `<Op>Params<Name>` (PathItem-level inline enums stay primitive, as in oapi-codegen), `$ref`'d enum/override components use the component type, arrays use `[]T`, `int8`…`uint64` / `byte` / `binary` formats map to their oapi-codegen types, and `x-go-type` / `x-go-type-import` / `x-go-type-name` are honoured.
- **Path parameter names no longer shadow generated identifiers.** Parameters named e.g. `resp`, `body`, `json`, `cfg`, or the client package alias are renamed with a trailing `_` instead of producing uncompilable code.
- **Vendor JSON request bodies compile.** `*+json` bodies (`application/merge-patch+json`, `application/vnd.api+json`, …) now call oapi-codegen's `<Op>With<MediaType>BodyWithResponse` with `<Op><MediaType>RequestBody`; exact `application/json` is preferred when an operation declares both.
- **Cookie parameters: correct signature and no duplicate cookies.** Operations whose only non-path params are cookies now pass oapi-codegen's `<Op>Params` argument (previously uncompilable). Required cookies are no longer sent twice (`session=; session=abc`): generated code uses the new `runtime.CookieParamsRequestEditor`, which replaces same-name cookies and keeps unrelated ones.
- **`content`-declared parameters are supported.** Parameters using `content: {application/json: …}` instead of `schema` now advertise the media type's schema in the tool input and are JSON-encoded on the wire in every location (path, query, header, cookie) across companion, proxy, and dynamic modes, matching oapi-codegen. Previously the input schema claimed `string` and the value could not be decoded. `runtime.ProxyParamSpec` gains a `ContentType` field.
- **`structuredContent` is always an object.** JSON responses whose root is an array, scalar, or `null` are now returned as text only; MCP requires `structuredContent` to be an object, and strict clients rejected the previous results.
- **Operations without an `operationId` call the right client method.** The fallback name now matches oapi-codegen (`GetPetsId`, not `GETPetsId`).
- **Proxy scaffold SDK pins track the current dependencies.** Generated proxy modules now use `modelcontextprotocol/go-sdk v1.8.0` and `mark3labs/mcp-go v1.5.0`, matching the versions this generator tests.
- **Path parameters reject dot segments.** A path parameter of `.` or `..` now fails with `invalid_path_param` in companion, proxy and dynamic modes. Previously the oapi-codegen client (companion) or the upstream server (proxy, dynamic) could resolve it to a different endpoint.
- **CLI diagnostics print once.** The generator's free-form warning lines are no longer written alongside the structured diagnostic list. Ctrl-C now cancels an in-flight spec load.
- **`pkg/dynamic` no longer writes to process stderr.** Spec diagnostics go to the new optional `dynamic.Config.Warnings` writer and are discarded when it is nil. An operation whose input schema cannot be compiled is now also reported there at startup, not only on its first call.
- **Dirty development builds no longer pin their version in proxy scaffolds.** A `+dirty` build version resolved to the clean commit and silently omitted local changes; such builds now require `-runtime-version`.
- **Uncompilable input schemas report status 500.** The `invalid_input_schema` tool error now carries a status, and `runtime.InputValidator.Err` exposes the compile error.

### Deprecated

- **`runtime.DecodeProxyParam` and `runtime.ReadResponseBody`.** Use `runtime.SerializeProxyParam`, which applies OpenAPI `style`/`explode`/`allowReserved`, and `runtime.ReadResponseBodyLimit`, which honours `runtime.WithMaxResponseBytes`. Generated code already uses the replacements; both functions keep working.

### Changed

- **New `examples/edge-cases`** compiles companion code against real oapi-codegen output for these shapes (path/header/cookie/`content` params, vendor bodies, response shapes) in `make regen-examples`, with e2e coverage in `tests/e2e/edge_cases_test.go`.
- **Regenerate companion code together with the runtime upgrade:** newly generated code references `runtime.CookieParamsRequestEditor` and `runtime.ProxyParamSpec.ContentType`.
- **kin-openapi v0.152 validates security requirements** against declared `securitySchemes`; specs referencing an undefined scheme now fail to load. Swagger 2.0 `collectionFormat: csv` now converts to `style: form, explode: false`.
- **Dependencies updated:** `getkin/kin-openapi` v0.152.0, `mark3labs/mcp-go` v1.5.0, `oapi-codegen/runtime` v1.8.0, plus indirect `oasdiff/yaml`, `oasdiff/yaml3` and `golang.org/x/*` bumps.
- **`make lint` runs a pinned golangci-lint v2 (v2.14.0) via `go run`**, and CI pins the same version instead of `latest`, so local and CI lint results match.

### Added — v1 production hardening

- **Provider-aware proxy schemas and strict OpenAI compatibility.** Generated proxy packages now expose standard, OpenAI, and provider-selecting registration entry points. The OpenAI surface follows strict-schema requirements recursively: object properties are all listed in `required`, OpenAPI-optional fields are nullable, and objects reject unspecified properties.
- **Fail-closed security with native OAuth client credentials and mTLS.** Proxy generation now preserves OpenAPI security OR/AND semantics; supports `apiKey`, Basic, Bearer, pre-acquired OAuth tokens, OAuth 2 client-credentials token acquisition/refresh, and OpenAPI 3.1 `mutualTLS`; and refuses to send an unauthenticated request when no declared alternative is satisfied. `openIdConnect` and `aws4-hmac-sha256` are supported through `runtime.WithRequestAuthProvider` for deployment-owned OIDC/SigV4 signers. A selected mTLS alternative requires `MTLS_CERT_FILE` and `MTLS_KEY_FILE` (with optional CA/server-name settings); manual integrations use `runtime.WithMTLSHTTPClient`, not the generic HTTP-client option.
- **Startup-time dynamic registration.** `pkg/dynamic.Register` can register tools directly from a local document or a fully bundled HTTPS document. Remote sources have a bounded body/time budget, no redirects or external references, and require a caller-selected HTTPS `BaseURL`; source-fetch and upstream clients are intentionally separate. Dynamic tools share proxy parameter, security, provider-schema, timeout, and response-boundary behavior.
- **OpenAPI parameter serialization.** Proxy and dynamic paths now apply `style`, `explode`, and `allowReserved` for supported path/query/header/cookie forms, including matrix, label, space/pipe-delimited arrays, deep objects, and cookie expansion. Unsupported location/style combinations are diagnostics rather than silently coerced.
- **Bounded upstream responses.** Proxy handlers use a 16 MiB default cap before buffering or base64-encoding an upstream response. Set `runtime.WithMaxResponseBytes` (or `dynamic.Config.MaxResponseBytes`) to choose a deployment-specific bound; oversized responses produce the machine-readable `response_too_large` tool error.
- **Embedded resources for generic binary responses.** PDF, video, octet-stream, XML, and other non-text/non-image/non-audio 2xx responses now surface as native embedded MCP blob resources through both adapters. They use an opaque content-addressed URN and carry no fetchable upstream URL; the response cap applies before projection.

### Added — native media result types

- **`image/*` and `audio/*` responses surface as native MCP content blocks.** A 2xx upstream response with an image or audio content type now produces an MCP `ImageContent` / `AudioContent` block (both SDK adapters, both companion and proxy modes), so MCP clients can render the media directly instead of receiving base64 text. The content-type parameters are stripped from the surfaced `mimeType` (`image/png; charset=binary` → `image/png`); classification follows the same precedence as before, so `+json` suffixes still win (`image/foo+json` stays JSON) and `image/svg+xml` counts as an image. New library surface: `runtime.CallToolResult` gains additive `Binary` / `MediaKind` / `MIMEType` fields, plus `runtime.NewToolResultImage` / `runtime.NewToolResultAudio` constructors and the `runtime.MediaKind` type. Together with embedded blob resources for other binary media, this closes the "Richer MCP result types" roadmap item.

### Changed — native media result types

- **2xx media responses no longer emit base64 text envelopes.** Images and audio use their native MCP blocks; other binary types use embedded blob resources. The payload now lives only in its native content block — duplicating multi-MB media as base64 text would double the wire size. HTTP status/header metadata (`_meta`) is unaffected.

### Added — MCP gap review

- **Tool annotations** — every generated tool now carries MCP annotation hints derived from its HTTP method (RFC 9110 semantics): GET/HEAD/OPTIONS/TRACE → `readOnlyHint` + `idempotentHint`, PUT → `idempotentHint`, DELETE → `idempotentHint` + explicit `destructiveHint`. The operation `summary` becomes the annotation `title`. New library type `runtime.ToolAnnotations` (+ `runtime.BoolPtr` helper, `Tool.Annotations` field); both SDK adapters forward the hints. Applies to companion and proxy modes.
- **Tool output schemas** — operations whose selected 2xx response is object-rooted JSON now declare an MCP `outputSchema` (new `output_<tool>` schema constants, `RawOutputSchema` populated). Array/scalar/non-JSON responses emit none (both SDKs require an object root). A `default` response feeds the output schema only when the operation declares no 2xx at all, so the classic "204 + default error" pattern doesn't advertise its error shape as output. The schema description notes that error results carry the `{status, headers, body}` envelope instead.
- **Parameter-object metadata in input schemas** — `description`, `example`, and `deprecated` declared on the Parameter object (not its schema) are now merged into the tool input schema; the schema's own keywords win on collision. Previously this metadata was silently dropped.
- **Deprecated operations surfaced** — `deprecated: true` on an operation now prefixes the tool description with `Deprecated.` (MCP has no native flag).
- **Webhook / link / nested-multipart-encoding diagnostics are now emitted** — the codes `dropped-webhook` (OpenAPI 3.1 top-level `webhooks`, including webhooks-only documents), `dropped-link` (response `links`, named per `<status>.<link>`), and `nested-multipart-encoding` (encoding metadata keyed by a nested binary field's name, which OpenAPI cannot address) existed but never fired; these spec features were dropped with no trace. All three are warnings and therefore visible to `-warnings-as-errors` pipelines.
- **Roadmap tracking** — the release introduced an explicit roadmap for gaps that were intentionally deferred at that point.
- **E2E coverage for `-openai-compat`** — `tests/e2e/cli_test.go` drives the real binary against the composition-heavy complex-schemas fixture and asserts the strict-dialect invariants (no `$ref`/`oneOf`/`anyOf`/`allOf`/`$defs`, `additionalProperties:false` forced). The generator-level invariants test also gained the recursive fixture.

### Fixed — MCP gap review

- **`-openai-compat` stack overflow on recursive schemas.** The strict dialect inlines every reference, and the inlining path had no recursion guard — a self-referential schema (e.g. a comment tree) recursed until the process crashed. Re-entrant conversions now truncate to a permissive object stub whose description names the recursive component.
- **Proxy scaffold SDK pins drifted from the tested versions.** The generated `go.mod` pinned `modelcontextprotocol/go-sdk v1.6.0` / `mark3labs/mcp-go v0.54.0` while this repo builds and tests against v1.6.1 / v0.55.1 — despite a comment claiming the pins track the repo. Now synced.
- **README CLI reference documents proxy mode.** `-mode`, `-module`, and `-sdk` were implemented and used in the Quick Start but missing from the flag reference block.

### Added

- **Multi-spec batch generation** — the `-spec` flag now accepts directories (walked recursively, filtered to `.yaml`/`.yml`/`.json`), glob patterns (stdlib `filepath.Glob` syntax: `*`, `?`, `[...]`), and comma-separated combinations of files / globs / directories. Single-file and URL inputs are unchanged. New package `pkg/batch` derives per-spec `PackageName` / `OutDir` / `ClientImport` from each matched spec's filename stem (`-out gen -spec apis/` writes `gen/billingmcp/billingmcp.mcp.go` etc.). `-client-import` is treated as a base path and the slug is appended with `path.Join` so generated import lines use forward slashes on every OS. Per-spec failures are accumulated and reported at end, exit code rolls up to `3` (`exitGenerate`); single-spec mode keeps its previous fail-fast behaviour and exit codes. Slug collisions (e.g. `v1/api.yaml` and `v2/api.yaml`) are reported with all source paths before any file is written. The flags `-package` and `-emit-v3` are rejected in batch mode (`exitUsage=1`) because they would produce ambiguous or overwriting output. `-list` is supported and groups operations by spec with `=== <path> ===` headers.
- **`pkg/loader.ExpandSpecArg`** — new exported helper for callers that want to resolve a `-spec`-style argument into a deterministic, sorted, deduplicated list of `loader.SpecRef` values (file paths or `http(s)://` URLs). Empty matches are surfaced as errors quoting the offending entry.
- **`generator.MCPPackageSuffix`** — exported constant (`"mcp"`) so `pkg/batch` and any future caller can derive consistent package names without re-encoding the convention.
- **`x-mcp` extension filtering** — spec authors can now mark individual operations, path-items, or the whole document with an `x-mcp: false` extension to exclude operations from MCP tool generation, or `x-mcp: true` to opt back in. Precedence is operation > path-item > document > generator default. Excluded operations emit an `excluded-by-x-mcp` info diagnostic; unrecognised values (e.g. `x-mcp: "maybe"`) emit an `invalid-x-mcp-value` warning and fall through to the next level so typos surface loudly. Boolean and string forms are both accepted (`true`/`false`/`"true"`/`"false"`), and `json.RawMessage` is handled for forward-compatibility with legacy kin-openapi versions.
- **`-exclude-by-default` CLI flag** / **`Options.ExcludeByDefault`** — inverts the document-wide fallback: when set, only operations explicitly opted in with `x-mcp: true` are generated. Useful for large specs where the author wants to publish a small curated subset as MCP tools without rewriting the rest of the document.
- **`-force` CLI flag** / **`Options.Force`** — required to overwrite an existing `*.mcp.go` output file. Without it, an already-present file is a fatal error (exit code 3) rather than a silent overwrite, so accidental re-runs over hand-edited or committed output are caught. A directory at the output path is rejected even with `-force` — removing it would be more destructive than overwriting a file. The repository's own `make regen-examples` target now passes `-force` via the new `GEN_FLAGS` variable.

### Added — proxy mode

- **`-mode=proxy` emission mode** — new first-class output: a runnable Go module (`main.go` + `go.mod` + `<pkg>/<pkg>.mcp.go` + `README.md`) that proxies MCP tool calls directly to the upstream HTTP API. No `oapi-codegen` step needed; the generated handlers build `*http.Request` objects via `http.NewRequestWithContext` and dispatch through `cfg.HTTPClient.Do`. Companion mode remains the default and its output is golden-test guarded.
- **`-module <import-path>` CLI flag** — required iff `-mode=proxy`. Becomes the `module` directive in the generated `go.mod`. In batch mode it's treated as a base path; each spec's slug is appended.
- **`-sdk={gosdk|mark3labs}` CLI flag** — picks which MCP SDK adapter the generated `main.go` imports. Defaults to `gosdk` (the official `modelcontextprotocol/go-sdk`). Ignored in companion mode.
- **`Options.Mode`, `Options.ModulePath`, `Options.SDK`** — library-level equivalents of the new flags.
- **Built-in authentication from `securitySchemes`** — proxy mode reads `components.securitySchemes` and emits one `applyAuth<Scheme>` helper per supported scheme. Credentials are read from environment variables at startup: `API_KEY_<NAME>` for `apiKey` schemes (any `in`: header / query / cookie), `BEARER_TOKEN_<NAME>` for `http` + `bearer`, `BASIC_AUTH_USERNAME_<NAME>` / `BASIC_AUTH_PASSWORD_<NAME>` for `http` + `basic`, `OAUTH2_ACCESS_TOKEN_<NAME>` for `oauth2` (treated as a pre-acquired Bearer; no token-exchange flow). Unsupported schemes (`openIdConnect`, `http` + `digest`, etc.) surface as `unsupported-security-scheme` warnings and are dropped from auth wiring rather than aborting the build.
- **`runtime.MissingCredentialError`** — typed error surfaced through the MCP `tools/call` response when a required env var is unset. The error names both the scheme and the env var so the user gets an actionable message instead of a silent upstream 401.
- **`runtime.ApplyAPIKey`, `runtime.ApplyBearer`, `runtime.ApplyBasic`** — public helpers used by the generated `applyAuth<Scheme>` functions; reusable from user code if needed.
- **`runtime.DecodeProxyParam`, `runtime.BuildProxyURL`, `runtime.EncodeJSONBody`, `runtime.EncodeFormBody`, `runtime.ReadResponseBody`** — new helpers consumed by the proxy template (and available to anyone constructing their own proxies on top of the runtime).
- **`generator.ParseSecuritySchemes` / `ResolveOperationSecurity`** — exported helpers that lower an OpenAPI 3 document's security model into the generator's `[]SecurityScheme` representation. Useful for tooling that wants to inspect a spec's auth surface without generating code.
- **E2E coverage** — `tests/e2e/cli_proxy_test.go` builds the generated scaffold, runs it as an MCP stdio server, and verifies (a) `initialize` returns a result; (b) a Bearer token in `BEARER_TOKEN_<NAME>` reaches the upstream `Authorization` header; (c) a missing required credential surfaces in the MCP error response with the env-var name.

### Fixed

- **Runtime options are now applied by generated handlers.** Companion and proxy handlers remove `WithExtraProperties` fields from arguments, place present values on `context.Context` via `ExtraProperty.ContextKey`, and apply `WithRequestTimeout` per tool call. Proxy handlers also expand `WithServerVariables` before building upstream URLs.
- **Proxy URL construction preserves base query strings correctly.** A server URL such as `https://api.example.com/v2?tenant=acme` now becomes `https://api.example.com/v2/<operation>?tenant=acme&...` instead of appending the operation path inside the query value.
- **Proxy path parameters use path-segment escaping.** Generated proxy code now escapes path placeholders with `url.PathEscape` semantics so spaces become `%20` rather than query-form `+`.
- **Generated path-parameter locals are collision-safe.** Distinct path parameter names that sanitise to the same Go identifier (`foo-bar` and `foo_bar`) now get deterministic suffixed local variable names instead of duplicate declarations.
- **`pkg/batch.Slug` rejects digit-leading stems.** A filename like `999.yaml` or `2024-api.yaml` previously slugged to `999`/`2024api` and produced a package name (`999mcp`) that fails to compile because Go identifiers cannot start with a digit. `Slug` now returns a clear error pointing at the offending filename so the user can rename it up front, matching the behaviour for the already-rejected empty-stem case.
- **`pkg/loader.ExpandSpecArg` no longer splits commas inside URL tokens.** Matrix parameters and OData `$select=a,b` values are common in real URLs; the previous split would yield bogus "matched no files" errors. The split heuristic is now "comma followed by whitespace separates entries"; a bare comma inside an `http(s)://` token is kept verbatim. A new unit test pins the behaviour.
- **CLI log prefixes prefer relative paths.** Batch-mode `=== <path> ===` headers and diagnostic prefixes now render the spec path relative to the working directory when that form is shorter and doesn't escape the tree, falling back to the absolute path otherwise. Underlying loader behaviour is unchanged — only the surface text is shorter.

### Added — robustness pass (Phase 1–4)

- **`runtime.NewToolResultFromHTTP(status, header, body, fallbackContentType)`** — canonical wrapper that preserves the upstream HTTP status code and a curated allowlist of response headers (`Location`, `ETag`, `Last-Modified`, `Cache-Control`, `Content-Type`, `Content-Disposition`, `Content-Language`, `Retry-After`, `WWW-Authenticate`, `Link`, plus up to 32 `X-*` headers) on `*CallToolResult`. JSON bodies surface as `StructuredContent` (unchanged shape); `text/*` bodies surface as `{"contentType","text"}`; binary bodies surface as `{"contentType","base64"}`; 204 / empty bodies surface as success with no `StructuredContent`; non-2xx responses become `IsError=true` with a `{"status","headers","body"}` envelope. Generated handlers now call this helper for every operation, so MCP clients can distinguish 201 + `Location` from 200, 304 from 200, etc.
- **`CallToolResult.StatusCode` + `CallToolResult.Headers`** — additive struct fields. Zero values when not from an HTTP round-trip; existing handlers that build the struct directly continue to compile.
- **Cookie parameter support** — `in: cookie` parameters are now first-class: exposed in the tool's input schema under a `cookie` group, decoded via `runtime.DecodeCookieParam`, and forwarded to the upstream client through a new `runtime.CookieRequestEditor` that satisfies oapi-codegen's `RequestEditorFn`.
- **`runtime.WithHTTPClient`, `runtime.WithRequestTimeout`, `runtime.WithServerVariables`** — option groundwork user code can call from `Register*` opts to customise the upstream HTTP client, set a per-tool-call deadline, and supply substitutions for OpenAPI server-URL templates.
- **`runtime.SubstituteServerVariables(template, vars)`** — helper to expand `{name}` placeholders in OpenAPI server URLs at runtime.
- **`runtime.DecodeArguments`** — shared argument decoder used by both adapters so the gosdk and mark3labs paths surface identical error semantics on malformed input.
- **`runtime.BuildHTTPMeta` + `runtime.HTTPMetaKey`** — adapters serialise the new HTTP status + headers onto the underlying SDK's `_meta` channel (go-sdk `Meta`, mark3labs `Meta.AdditionalFields`) under `openapi-go-mcp/http`, so MCP clients can read both regardless of which SDK is wired up.
- **`ExtraProperty.Type`** — extra-property declarations may now request `number`, `integer`, or `boolean` shapes in addition to the previous string-only path. Unknown types fall back to string rather than emit invalid schema.
- **Structured generator diagnostics** — `generator.CollectOperations` and `generator.Generate` now return `[]Diagnostic` alongside the error. Stable `Code` values (`dropped-callback`, `unsupported-parameter-style`, `shadowed-parameter`, `dropped-server-variables`, `dropped-security-requirement`, `content-type-header-override`, …) make findings machine-readable; the legacy `Options.Warnings` stream is preserved.
- **`-warnings-as-errors` CLI flag** — exit code `4` when any warning-level diagnostic fires, useful for failing CI on spec regressions.
- **Distinct CLI exit codes** — `0` ok / `1` usage / `2` bad input / `3` generation failure / `4` warnings-as-errors. CI pipelines can branch on the code.
- **URL-based spec loading** — `loader.Load` now dispatches `http(s)://` paths to `loader.LoadFromURL(ctx, url, opts...)`, which enforces a 32 MiB body cap and a 30 s timeout (both `URLLoadOption`-configurable). The CLI's `-spec` flag accepts URLs without any extra ceremony.
- **`loader.URLLoadOption` knobs** — `WithHTTPClient`, `WithMaxBodySize`, `WithTimeout` for custom transports / proxies / mTLS / auth headers.
- **Collision detection at codegen time** — `Render` rejects `ClientImport` paths whose base segment collides with Go reserved words or with packages the generated file already imports (`context`, `json`, `runtime`), and refuses operations whose `ToolName`s mangle to the same const identifier (`get-pet` vs `get_pet` would have silently produced duplicate decls).
- **CWD-robust e2e tests** — `tests/e2e/cli_test.go` now walks up looking for `go.mod` instead of assuming a fixed depth.
- **`make smoke-all`** — exercises both the gosdk and mark3labs backends so adapter parity is verified at the protocol layer.

### Changed — robustness pass (Phase 1–4)

- **`runtime.HandleError` JSON-marshal fallback is no longer recursive** — when the inner payload fails to encode, the helper synthesises a fixed-shape error string with `fmt.Sprintf` and returns; previously the fallback could re-enter the encoder.
- **`runtime.ToolError`** gained a `Cause error` field and an `Unwrap()` method, so callers can `errors.Is`/`errors.As` to inspect the underlying parse/decode failure. All call sites in `pkg/runtime/http.go` were updated to populate it.
- **Adapter parity** — `pkg/runtime/gosdk` and `pkg/runtime/mark3labs` route through the shared `DecodeArguments` helper, so the same MCP `arguments` payload yields the same `*runtime.CallToolResult` regardless of which backend is loaded. The gosdk adapter no longer surfaces malformed-input parses as protocol errors; both now produce an `IsError` tool result the LLM can self-correct from.
- **`generator.CollectOperations` signature** — now returns `([]Operation, []Diagnostic, error)`. Internal callers (`Render`, `Generate`) plumb the diagnostics through; the CLI prints them grouped by severity. The `Options.Warnings` `io.Writer` continues to receive a free-form line per finding for backwards compatibility.
- **`generator.Generate` signature** — now returns `([]Diagnostic, error)`.
- **Generated handlers** — every operation's success path now reads `resp.HTTPResponse.Header` via a small `headerOf(*http.Response)` helper emitted into the file and routes through `runtime.NewToolResultFromHTTP`. Out-of-tree code that pattern-matched on the previous `runtime.NewToolResultJSON(resp.Body)`/`NewToolResultBinary`/`NewToolResultText` lines must rerun the generator.
- **`callArgs` template helper** — returns `(string, error)` instead of panicking on an unhandled body kind; `Render` now surfaces the failure cleanly.
- **Loader file-read errors include the absolute path + CWD** so relative-path confusion is debuggable from a single line.
- **CLAUDE.md** — Go-version reference updated to match `go.mod` (1.26.x) and the current CI matrix.

### Earlier (Phase 0)

- **`examples/todos` split into two binaries** — the example is now `examples/todos/server` (a real `net/http` service with `-addr` flag, request log middleware, `/healthz`, and graceful `SIGINT`/`SIGTERM` shutdown) and `examples/todos/mcp` (an MCP proxy that connects via HTTP). The MCP proxy reads `TODOS_BASE_URL` (default `http://localhost:8080`), pings `/healthz` once at startup with a 2 s timeout, and logs a non-fatal warning if unreachable. The previous in-process `httptest.Server` bundling is removed in favour of running the two halves separately, matching how the pattern is actually deployed. The README documents the two-terminal workflow and updated MCP-host configs.

## [0.1.1] — 2026-05-16

### Added

- **`-prefer-content-type` flag** — when an operation declares multiple request content types, override the default JSON → form → multipart → octet → text → xml priority by naming the spec content type to use. Falls back to the priority order when the preferred type isn't declared on a given op.
- **OpenAPI `discriminator` description hint** — schemas that carry a `discriminator` (with optional `mapping`) now surface the property name and mapping keys in the description, so callers can pick the right branch without the source spec.
- **Multipart `encoding[field]` metadata** — per-part `Content-Type` overrides declared on a multipart body's `encoding` map are now propagated through `runtime.RequestFilePart` to each file part the runtime writes.
- **Nested multipart binary fields** — `format:binary` leaves inside nested objects are detected, rewritten to base64 strings, and extracted from the surrounding object at request time. The residual object (after extraction) is sent as a JSON form field; if extraction leaves it empty, the field is omitted.
- **Content-Type header parameter collision warning** — when a spec declares a `Content-Type` header parameter alongside a non-JSON body, the generator now writes a warning to `Options.Warnings` (defaults to stderr) noting the parameter will be overridden by the body's content type.
- **Non-JSON response decoding** — the generator now picks a wrapper per operation's primary 2xx response: `NewToolResultJSON` for JSON (unchanged), `NewToolResultText` for `text/*`, and a new `NewToolResultBinary([]byte, contentType string) *CallToolResult` for `application/octet-stream`, `application/xml`, and other raw responses. Binary bodies are base64-encoded into `Text` and surfaced as `{"contentType","base64"}` in `StructuredContent`.
- **CI `examples` job** — runs `make regen-examples` with pinned oapi-codegen v2.7.0 on every push, then `git diff --exit-code` so an unsynced generator change fails CI before merge.
- **`examples/todos` end-to-end example** — fully self-contained demo: the binary starts an in-memory HTTP backend (`backend.go`), points an oapi-codegen client at it, and serves the generated MCP layer over stdio. Covers GET/POST/PUT/DELETE with path params, query params, and JSON request bodies in one `go run ./examples/todos`. `TODOS_BASE_URL` overrides the embedded backend. Ships a dedicated `examples/todos/README.md` with copy-pasteable MCP client configs for Claude Desktop, Claude Code, Cursor, VS Code, and MCP Inspector.

### Changed

- **`runtime.BuildMultipartBody` signature** — second argument is now `[]runtime.RequestFilePart` instead of `[]string`. Generated code is updated automatically; out-of-tree callers must migrate. (Pre-1.0; no compatibility shim.)
- **`generator.CollectOperations` signature** — now takes `Options` instead of a `bool openAICompat`, threading `PreferContentType` and `Warnings` through alongside the dialect flag.
- **GoReleaser config migrated** — `dockers` + `docker_manifests` → single `dockers_v2` multi-platform block; `brews` → `homebrew_casks` (the v2 successor for CLI tools). Local `goreleaser check` is now deprecation-warning-free.
- **`oapi-codegen` configs in `examples/*/gen/*/oapi.yaml`** — output paths now name the destination explicitly (`examples/.../gen/foo/foo.gen.go`) so `make regen-examples` works regardless of cwd quirks. Previously some configs wrote `foo.gen.go` to the repo root.

### Fixed

- `make regen-examples` is now idempotent: a second run produces no diff. Previously the oapi-codegen step landed some `*.gen.go` files at the repo root because the `output:` field was a bare filename interpreted relative to cwd.
- **`Dockerfile` multi-platform COPY** — `dockers_v2` stages binaries under `<os>/<arch>/<binary>` in the build context, but the Dockerfile did a flat `COPY openapi-go-mcp …` and the release docker build failed with `"/openapi-go-mcp": not found`. The Dockerfile now declares `ARG TARGETOS` / `ARG TARGETARCH` (auto-populated by BuildKit) and copies from `${TARGETOS}/${TARGETARCH}/openapi-go-mcp`. Verified locally with `docker buildx build --platform linux/amd64,linux/arm64` against a reproduced goreleaser staging layout.

## [0.1.0] — 2026-05-16

Initial public release.

### Added

- **CLI `openapi-go-mcp`** — reads OpenAPI 3.0 / 3.1 / Swagger 2.0 specs and generates a `*.mcp.go` file per spec. Each operation becomes an MCP tool whose handler forwards to an `oapi-codegen` `ClientWithResponsesInterface`.
- **Request body kinds** — `application/json`, `application/x-www-form-urlencoded`, `multipart/form-data` (binary fields accepted as base64), `application/octet-stream`, `text/*`, and `application/xml` + raw-string fallback for any other content type. When an operation declares multiple, the generator picks deterministically (JSON → form → multipart → octet → text → xml → first). Three new runtime helpers — `BuildMultipartBody`, `BuildBase64BytesBody`, `BuildStringBody` — handle the encoding.
- **Format-aware Go types for path parameters** — `format: uuid` / `email` / `date` produce typed wrappers (`openapi_types.UUID`, `openapi_types.Email`, `openapi_types.Date`); `format: date-time` produces `time.Time`. Required extra imports are emitted automatically.
- **`pkg/loader`** — spec ingestion with auto-conversion of Swagger 2.0 via `kin-openapi/openapi2conv`. Exports `Load`, `WriteV3YAMLJSONOnly`, `IsJSONContentType`.
- **`pkg/generator`** — operation walk, JSON-Schema conversion (draft-07 compatible, recursion-safe via `$defs`), `text/template` driven Go-source emission with gofmt post-pass.
- **`pkg/runtime`** — MCP-library-agnostic types (`MCPServer`, `Tool`, `CallToolRequest`, `CallToolResult`), JSON decode helpers (`DecodePathParam`, `DecodeBody`, `DecodeParamsCombined`), functional options (`WithNamePrefix`, `WithExtraProperties`).
- **`pkg/runtime/gosdk`** — adapter for the official `modelcontextprotocol/go-sdk`.
- **`pkg/runtime/mark3labs`** — adapter for `mark3labs/mcp-go`. Generated code is unchanged when switching between the two.
- **`-openai-compat` flag** — emits OpenAI-tool-compatible JSON Schema (no `$ref`, no `oneOf`/`anyOf`/`allOf`, `additionalProperties:false` on every object).
- **`-emit-v3` flag** — converts a Swagger 2.0 spec to OpenAPI 3 YAML, pruning non-JSON content types from response bodies. Works around an oapi-codegen v2.7.0 quirk with responses exposed under multiple content types. Request bodies are preserved so downstream oapi-codegen emits the matching Formdata / Multipart / WithBody helpers.
- **`-list` flag** — print operations in the spec and exit.
- **`-version` flag** — print build metadata (GoReleaser-injected `version` / `commit` / `date`, falling back to `runtime/debug.BuildInfo`).
- **Examples** — `petstore` (go-sdk), `petstore-mark3labs`, `swagger2-petstore`, `users-api`, `library` (v2 → v3 end-to-end), `complex` (recursive `$ref` / oneOf / allOf / enums / formats), `non-json-bodies` (every non-JSON request kind).
- **Distribution channels** — pre-built binaries on every tagged release (darwin/linux/windows × amd64/arm64), Homebrew formula via `dipjyotimetia/homebrew-tap`, and a multi-arch container image at `ghcr.io/dipjyotimetia/openapi-go-mcp`. Driven by `.goreleaser.yml`; release workflow runs on `v*` tag push.

### Tests

- Golden test for generator output (`pkg/generator/golden_test.go`); refresh via `UPDATE_GOLDEN=1`.
- End-to-end OpenAI-compat invariants test running across the petstore and non-JSON-bodies fixtures (`pkg/generator/openai_compat_test.go`).
- Loader unit tests including `TestPruneNonJSONContent_KeepsRequestBodiesPrunesResponses` and `TestLoad_Swagger2_FormDataConverts`.
- Runtime unit tests for every body builder (`BuildMultipartBody` covers form fields, file fields, multiple-files deterministic ordering, non-string file rejection, missing body; `BuildBase64BytesBody` / `BuildStringBody` cover the happy + wrong-type + missing paths).
- Stdio end-to-end tests across 5 fixtures (`tests/e2e`):
  - **Petstore v3** — basic JSON body and primitive path/query (gosdk + mark3labs adapter parity).
  - **Users API v3** — UUID path params, multi-path params, required headers, PUT / PATCH / DELETE, no-param operations, bad-UUID error path.
  - **Library Swagger 2.0** — full v2 → v3 → oapi-codegen → MCP pipeline.
  - **Complex Schemas** — recursive `$ref` in `$defs`, oneOf, allOf, enums, date-time/uuid formats, nullable.
  - **Non-JSON bodies** — form / multipart (with file part byte-level verification) / octet (base64 round-trip) / text/plain / XML.
- CLI integration tests (`tests/e2e/cli_test.go`): build sanity, `-list`, missing-flag exit, `-emit-v3` round-trip with response-only pruning, generated-file structural invariants.

### Known limitations

> **Note (historical):** this list describes v0.1.0 as released. Several items were addressed later: non-JSON response decoding, nested multipart binary fields, and multipart `encoding[field]` content-type metadata shipped in v0.1.1 (see its Added section above); the `discriminator` description hint also shipped in v0.1.1. The current limitations list lives in [`architecture.md`](architecture.md#known-limitations).

- Only `application/json` response bodies are decoded into structured JSON; non-JSON responses are surfaced as raw bytes via `NewToolResultJSON` (the `Text` field is populated, but `StructuredContent` may be malformed for non-JSON payloads). *(Superseded in v0.1.1.)*
- Multipart binary-field rewrite covers only top-level properties; nested binary leaves are not detected. *(Superseded in v0.1.1.)*
- Multipart `encoding[field]` metadata (per-part content-type, custom headers, style) is ignored — every file part is sent as `application/octet-stream`. *(Per-part content-type shipped in v0.1.1 for top-level fields; custom headers/style remain unsupported.)*
- A spec header parameter named `Content-Type` is silently overridden by oapi-codegen's `<Op>WithBodyWithResponse` for non-JSON request bodies. *(A generator warning for this shipped in v0.1.1.)*
- Streaming responses (SSE, chunked) surface as raw bytes; no first-class streaming support yet.
- No dynamic (no-codegen, reflection-based) registration path yet. *(Superseded by the startup-only `pkg/dynamic` path.)*
- `discriminator` is dropped during schema conversion — JSON Schema has no direct equivalent. *(Surfaced as a description hint since v0.1.1.)*

[Unreleased]: https://github.com/dipjyotimetia/openapi-go-mcp/compare/v0.1.1...HEAD
[0.1.1]: https://github.com/dipjyotimetia/openapi-go-mcp/releases/tag/v0.1.1
[0.1.0]: https://github.com/dipjyotimetia/openapi-go-mcp/releases/tag/v0.1.0
