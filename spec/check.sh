#!/bin/sh
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"
cache_dir="${TMPDIR:-/tmp}/kogen-build-spec-$(pwd | cksum | awk '{print $1}')"
mkdir -p "$cache_dir"
GOFLAGS=-trimpath go vet -tags spec ./spec
GOFLAGS=-trimpath go build -buildvcs=false -o "$cache_dir/kogen-build" ./cmd/kogen-build
GOFLAGS=-trimpath go test -c -vet=off -buildvcs=false -tags spec -o "$cache_dir/spec.test" ./spec
(cd spec && KOGEN_BUILD_SPEC_BIN="$cache_dir/kogen-build" "$cache_dir/spec.test" -test.count=1)
