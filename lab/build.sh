#!/bin/bash
set -euo pipefail
umask 077
d="$(cd "$(dirname "$0")" && pwd)"
core="${CLASH_DIR:-$d/../Clash}"
export GOTOOLCHAIN=local GOPROXY=off
cd "$core/bind/clash"
python3 - "$d" <<'PY'
from pathlib import Path
import sys,json
lab=Path(sys.argv[1])
dest=Path.cwd()/'lab_session_sweep.go'
assert not dest.exists()
(lab / 'overlay.json').write_text(json.dumps({'Replace':{str(dest):str(lab/'sweep.go')}}))
PY
if [[ "$1" == ios ]]; then
 export GOOS=ios GOARCH=arm64 CGO_ENABLED=1 CC="$d/ios-clang"
fi
go build -p 4 -mod=readonly -overlay "$d/overlay.json" -tags with_gvisor,cmfa,with_quic,with_low_memory,no_easytier -o "$d/idle-$1" "$d/idle.go"
