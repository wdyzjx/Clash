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
source_dir="$d"
modfile="$core/bind/clash/go.mod"
if [[ "${TRACE:-0}" == 1 ]]; then
 source_dir="$(mktemp -d "$d/tmpXXXXXX")"
 trap 'python3 -c "import shutil,sys; shutil.rmtree(sys.argv[1])" "$source_dir"' EXIT
 python3 "$d/trace.py" "$source_dir"
 modfile="$source_dir/trace.mod"
fi
go build -modfile="$modfile" -p 4 -mod=readonly -overlay "$source_dir/overlay.json" -tags with_gvisor,cmfa,with_quic,with_low_memory,no_easytier -o "$d/idle-$1" "$source_dir/idle.go"
