# Vendored LSAP solver

This directory contains the minimal source subset of
[`github.com/ryanjoneil/ap`](https://github.com/ryanjoneil/ap) v0.9.0 used by
`internal/graphlayout`:

- the root assignment types;
- the `lsap` sparse/dense Hungarian solver;
- its `internal/graph` and `internal/intmath` helpers.

The only local modification is lowering the `go` directive in this directory's
`go.mod` from `1.27` to `1.22`; the selected source compiles with the
repository's Go 1.22+ toolchain. The upstream module's `go.mod` requires Go
1.27, which is not the repository's toolchain.

The upstream Apache-2.0 license is preserved in `LICENSE`.
