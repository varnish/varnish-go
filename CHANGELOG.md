# Changelog

## Unreleased

- **New**: `varnish.VarnishBuilder.Storage()` / `vtest.VarnishTestBuilder.Storage()` — append `-s` storage backend specifications to the varnishd command line, so a test can run on sized malloc or on MSE instead of only varnishd's default. Not calling it emits no `-s`, leaving existing behaviour unchanged
- **Fix**: `log` — `LogReader.Run` no longer reconnects on VCL loads, only on worker restarts, like varnishlog. This fixes a SIGSEGV with `GroupingRaw` and duplicate records with `SetBacklog(true)`, both hit by `vtest`'s record collector
- **Fix**: `adm` — the header of every message is checked against the format varnishd writes (a three-digit status, a space, the body length left-aligned in eight characters, a newline) and the body is read as it arrives. A malformed header used to end the program with a panic or an out-of-memory error, also before authentication in `Accept`, and a large announced length was allocated before any of the body arrived ([#41](https://github.com/varnish/varnish-go/issues/41))
- **Fix**: `adm` — `Ask`, `AskRaw` and every typed method refuse an argument holding a newline, a carriage return or a NUL byte, before anything is sent. varnishd ends a command at the first two, so such an argument used to send a second command, and it ignores what follows a NUL. `VCLInline` still sends its heredoc; callers that built a heredoc through `Ask` themselves must use `VCLInline` ([#42](https://github.com/varnish/varnish-go/issues/42))
- **New**: `adm.StatusError` and the `adm.Status…` constants (the status codes of `vcli.h`) — `Ask` and the typed methods return a `*StatusError` with the command, the status and the message when varnishd answers with a status other than 200, so that a caller can tell an unknown command (101), an answer cut at `cli_limit` (201) or a refusal (300) from a broken connection. The text of `Ask`'s error is unchanged; `PanicShow`, `PanicClear` and `Quit` now use the same text
- **New**: `adm` — `Connect`, `ConnectRaw` and `Accept` work with an instance started with `-S none`: a first message with status 200 is the banner, and a working directory without a `-S` segment needs no secret. When varnishd asks for authentication and no secret was given, the error is `adm.ErrNoSecret`. The secret file is read only when varnishd asks for it, and a refused authentication no longer puts the answer to the challenge in its error
- **New**: `adm.New()` returns a `*adm.ConnBuilder` that configures a connection before opening it: `SetName` (varnishd's `-n`), `SetAddresses` (one or more `-T` addresses, tried in order, without reading the working directory), `SetSecret` (the content of the secret, so that no file is opened) and `SetSecretFile` (`-S`), then `Connect(ctx)` or `Accept(ctx, listener)` for `-M`. `Connect`, `ConnectRaw` and `Accept` are now shortcuts for it, with unchanged signatures
- **Fix**: `adm` — `Connect` with an empty name finds the default instance as varnishadm does: `$VARNISH_DEFAULT_N` when it is set and not empty, else `/var/lib/varnish/varnishd`, then `/var/lib/varnish/<host name>`, the default of Varnish Enterprise 6.0, which used to be missed. When no instance answers, the error gives the failure of each

## v0.2.0 — 2026-08-15

- **Breaking**: `vtest.VarnishBuilder` renamed to `vtest.VarnishTestBuilder`; `vtest.New()` now returns `*VarnishTestBuilder`

- **New**: `varnish` package — generic, non-test-specific `varnishd` process management, extracted from `vtest`. `vtest.VarnishTestBuilder` now wraps it, layering test-only conveniences (inline VCL, backend injection, always-on VSL/syslog accumulation) on top
- **New**: `vcl` — parse Varnish Configuration Language into an AST and render it back. `vcl.NewParser(input)` builds a parser (chainable options for max errors, inline C, missing version declarations, subroutine validation, and include resolution), `Parse()` returns a `*vcl.Vcl`, and `String()` / `AST()` render it or expose the parsed `*ast.Program`. Unlike the other packages, this one is pure Go — no CGo and no libvarnishapi. Vendored from [github.com/perbu/vclparser](https://github.com/perbu/vclparser) under BSD-3-Clause; see `sdk/vcl/NOTICE.md`
- **New**: `vcl.Vcl.RenderBuilder()` — configure how a parsed `Vcl` renders back to VCL source: `SpaceIndent(n uint)` sets the indentation width (0 for flat output), `RemoveComments(bool)` controls whether comments are stripped. `Vcl.String()` is now a shortcut for `RenderBuilder().SpaceIndent(4).Render()`
- **New**: `stat` - Added support for inclusion and exclusion of fields when creating a `StatReaderBuilder`
- **Fix**: `vtest` — listener addresses are now built with `net.JoinHostPort` instead of a naive `%s:%d` format, fixing broken URLs for IPv6 listeners

## v0.1.2 — 2026-07-20

- **New**: `vtest.VarnishBuilder.SetEnv()` / `ClearEnv()` — control the environment `varnishd` is started with, to allow parallel `varnishd` processes to run with different environment variables. `SetEnv` rejects keys that don't follow POSIX environment variable name syntax (`[A-Za-z_][A-Za-z0-9_]*`); the error is deferred and returned by `Start()`. Setting the same key twice replaces the previous value.
- **Fix**: `vtest` — the default `VARNISH_LICENSE` is now only set if the inherited environment didn't already contain it.
- **Fix**: `log` — `Record.Data` no longer includes the terminating NUL byte of text records; the switch to `C.GoStringN` for binary records embedded a trailing `\0` in every text record, breaking exact-match comparisons on `Data`
- **Fix**: `vtest` — `Start` now terminates the varnishd process when startup fails partway (bad VCL, admin socket errors); previously every failed `Start` leaked a running varnishd
- **Fix**: `vtest` — `VarnishBuilder.Parameter(name, value)` now appends `-p name=value` as documented; previously the two strings were appended as raw arguments, so parameters never took effect unless callers passed `Parameter("-p", "name=value")`
- **Fix**: `vtest` — `VarnishBuilder.Backend` with an https URL now emits a TLS backend on Varnish Enterprise (certificate verification off, suited to self-signed test backends); previously the scheme was parsed but ignored and the backend spoke plaintext to port 443. On Varnish Cache, `Start` returns an error for https backends
- **Changed**: `vtest` — the workdir is created with `os.MkdirTemp` and honors TMPDIR instead of being hardcoded under `/tmp`; removes the `github.com/google/uuid` dependency

## v0.1.1 — 2026-06-22

- **New**: `adm.BackendEntry.VCLName()` — returns the VCL portion of the backend's full name (everything before the first dot)
- **New**: `adm.BackendEntry.ShortName()` — returns the backend portion of the full name (everything after the first dot)
- **Fix**: `adm.BackendList` — now lists all the backends instead of just the active vcl's ones

## v0.1.0 — 2026-06-20

- **Breaking**: all `adm.Conn` methods, `Connect`, `ConnectRaw`, and `Accept` now take `context.Context` as their first argument; context deadline is forwarded to the connection, and cancellation interrupts in-progress I/O by expiring the connection deadline
- **Breaking**: `adm` — `Connect`, `ConnectRaw`, and `Accept` now return `*Conn` instead of `Conn`; eliminates copying of non-copyable sync primitives

- **New**: `adm.Conn.Version()` — queries the admin banner and returns `BannerVersion` with `IsEnterprise bool`, `Version string`, and `Revision string`; errors if the version line cannot be parsed
- **New**: `adm.TLSCertEntry` — extended with Varnish Enterprise fields (`Name`, `Expiry`, `Staple`, `ClientVerify`, `CRL`); `TLSCertList` now parses both Varnish Cache (flat array) and Varnish Enterprise (nested `frontends`/`fqdns`) output, branching on `Conn.Version()`

- **Fix**: `adm` — `VCLInline` heredoc marker is now derived from the SHA256 of the VCL content; a random marker could collide with content, truncating the upload
- **Fix**: `adm` — `BackendSetHealth` no longer requires exactly one dot in the pattern; `*` alone is valid and selects all backends
- **Fix**: `adm` — removed debug `fmt.Printf` from the secret-file read failure path in `authenticate`; the error was printed to stdout instead of being returned
- **Fix**: `adm` — `BackendList` and `BanList` timestamp conversion now applies `math.Round` before truncating nanoseconds to avoid floating-point precision loss
- **Fix**: `adm` — `parseJSONSingle` now returns an error if the server sends more than one item instead of silently discarding extras

## v0.0.14 — 2026-06-16

- **Breaking**: `adm.TLSCertLoad` — second argument changed from `keyFile string` to `opts ...TLSOption`; accepts optional cert ID, frontend, key file, protocols, ciphers, cipher suites, default-cert flag, and server-cipher-order flag

## v0.0.13 — 2026-06-16

- **New**: add `VCLTemperature.String()` to `adm.Conn`

## v0.0.12 — 2026-06-02

- **New**: add `TLSCertList` and `TLSCertDiscard` to  `adm.Conn`

## v0.0.11 — 2026-05-30

- **New**: `adm.Conn` now has typed methods for (almost) all known `varnishadm` commands

## v0.0.10 — 2026-05-26

- **New**: `vtest` now has TLS helper to start `varnish` listening to HTTPS
 
## v0.0.9 — 2026-05-20

- **New**: `log` — named tag variables (`log.TagReqURL`, `log.TagRespStatus`, …) covering the union of all known VSL tags across Varnish OSS and Enterprise; values resolved at init via `VSL_Name2Tag`, zero if absent from the installed version

## v0.0.8 — 2026-05-13

- **New**: `vtest` — `CounterChecker.AssertEquals(t, n)` calls `t.Fatal` if the counter doesn't reach `n`
- **Fix**: `vtest` — example and test cleanup for `AssertStart` and `CounterChecker`

## v0.0.7 — 2026-05-12

- **New**: `vtest` — `VarnishBuilder.AssertStart(t)` calls `t.Fatal` if Varnish fails to start; stderr/stdout logs included in the error message
- **New**: `vtest` — `CounterChecker` — wait for VSC counters to satisfy conditions (`Equals`, `AtLeast`, `AtMost`, `GreaterThan`, `LessThan`, `WithTestFunction`)
- `vtest` now captures stdout/stderr from the Varnish process; access via `SysLogs()`
- `vtest` handles Varnish license files (Varnish Enterprise)

## v0.0.6 — 2026-05-11

- **Fix**: `log` — include compilation error output in returned error message
- **Fix**: `log` — remove unused `nextRecord` helper

## v0.0.5 — 2026-05-11

- **New**: `version` package — reports installed Varnish edition (open-source or Enterprise), version string, and commit hash at compile time via `vmod_abi.h`
- **Fix**: `log` — `VSL_Next` no longer called on uninitialized cursors; Varnish Enterprise provides non-NULL cursors with a NULL `priv_tbl` that would otherwise trigger an internal assert
- **CI**: test matrix now covers both Varnish and Varnish Enterprise; fail-fast disabled

## v0.0.4 — 2026-05-08

- **New**: `log` package — stream and filter VSL transactions from a live Varnish instance or binary file, equivalent to `varnishlog`
- `vtest` now collects VSL records in the background; access them via `Records()`, `RecordChannel()`, or `TransactionChannel()`

## v0.0.3 — 2026-05-07

- **Changed**: `stat.Update()` is now only required to detect newly added or removed counters; existing counters update in place without an explicit call

## v0.0.2 — 2026-05-06

- **New**: `stat` package — poll VSC counters from Varnish Shared Memory, equivalent to `varnishstat`

## v0.0.1 — 2025-09-26

- Initial release
- `vtest` package — spawn ephemeral Varnish instances for testing VCL, Go-native alternative to the `varnishtest` tool
- `adm` package — admin socket client, equivalent to `varnishadm`
