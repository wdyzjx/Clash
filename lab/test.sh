#!/bin/bash
set -euo pipefail
umask 077
lab="$(cd "$(dirname "$0")" && pwd)"
core="${CLASH_DIR:-$lab/../Clash}"
export GOTOOLCHAIN=local GOPROXY=off
cd "$core/bind/clash"
tags=with_gvisor,cmfa,with_quic,with_low_memory,no_easytier
pkg=github.com/ProjectClash/Clash/adapter/outbound
filters="$(sed -nE 's/^func (Test[[:alnum:]_]+)\(.*/\1/p' ../../adapter/outbound/clash_{session_release,tailscale_login,tailscale_idle,node_catalog_review}_test.go session_release_test.go node_pages_login_test.go | paste -sd '|' -)"
test -n "$filters"
go test -p 4 -count=1 -v -race -mod=readonly -tags "$tags" -run "^($filters)$" "$pkg" .
go test -p 4 -count=1 -v -mod=readonly -tags "$tags,no_tailscale" -run '^Test(AProbedNodeIsReleasedWhenNothingUsesIt|TheSweepReleasesAUserSessionAfterItsIdlePeriod)$' "$pkg" .
go vet -mod=readonly -tags "$tags" "$pkg"
