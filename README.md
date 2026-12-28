# Go SDK for Varnish

[![CI](https://github.com/varnish/varnish-go/actions/workflows/ci.yml/badge.svg)](https://github.com/varnish/varnish-go/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/varnish/varnish-go.svg)](https://pkg.go.dev/github.com/varnish/varnish-go)

**Important**: this is a work-in-progress. Bugs and feature requests welcome via [issues](https://github.com/varnish/varnish-go/issues) or [pull requests](https://github.com/varnish/varnish-go/pulls).

All packages except `adm` and `vcl` require [libvarnishapi (varnish-dev or varnish-devel)](https://varnish.org) (open-source or Enterprise) and CGo.

## Packages

### [`vtest`](https://pkg.go.dev/github.com/varnish/varnish-go/vtest) — spawn Varnish instances for testing

Go-native alternative to the [`varnishtest`](https://varnish-cache.org/docs/trunk/reference/varnishtest.html) tool.
Spin up a real Varnish process, make HTTP requests against it, and inspect VSL logs — all from regular Go tests.

```shell
go get github.com/varnish/varnish-go/vtest
```

### [`log`](https://pkg.go.dev/github.com/varnish/varnish-go/log) — stream VSL transactions

Read and filter [Varnish Shared Log](https://varnish-cache.org/docs/trunk/reference/vsl.html) transactions from a live instance or a binary file, equivalent to `varnishlog`.

`log/tags.go` exposes named variables for every known VSL tag across Varnish OSS and Enterprise (e.g. `log.TagReqURL`). Values are resolved at startup; tags absent from the installed Varnish version are left as zero.

```shell
go get github.com/varnish/varnish-go/log
```

### [`stat`](https://pkg.go.dev/github.com/varnish/varnish-go/stat) — read statistics counters

Poll VSC counters from Varnish Shared Memory, equivalent to `varnishstat`.

```shell
go get github.com/varnish/varnish-go/stat
```

### [`adm`](https://pkg.go.dev/github.com/varnish/varnish-go/adm) — admin socket client

Send CLI commands to a running Varnish instance, equivalent to `varnishadm`. Pure Go, no CGo and
no libvarnishapi required.

```shell
go get github.com/varnish/varnish-go/adm
```

### [`version`](https://pkg.go.dev/github.com/varnish/varnish-go/version) — installed Varnish version

Reports the installed Varnish edition (open-source or Enterprise), version string, and commit hash, resolved at compile time from `vmod_abi.h`.

```shell
go get github.com/varnish/varnish-go/version
```

### [`vcl`](https://pkg.go.dev/github.com/varnish/varnish-go/vcl) — parse and render VCL

Parses Varnish Configuration Language (VCL) source into an AST, and renders it back. Pure Go,
no CGo and no libvarnishapi required, like `adm`.

```go
v, err := vcl.NewParser(input).Parse()
if err != nil {
    // handle error
}
fmt.Print(v.String()) // re-rendered VCL
prog := v.AST()        // the parsed *ast.Program
```

```shell
go get github.com/varnish/varnish-go/vcl
```
