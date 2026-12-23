#!/bin/bash
# Run this explicitly on an Apple Silicon Mac with Xcode and the iOS 26.5 runtime.
# CLASH_DIR points to a patched checkout. All device operations use our new UUID.
set -euo pipefail
umask 077
cd "$(dirname "$0")"
test ! -e simid || { echo 'A simulator session already exists here.' >&2; exit 1; }
(cd control && GOTOOLCHAIN=local GOPROXY=off go build -p 4 -mod=readonly -o testsrv .)
chmod u+x ios-clang
bash build.sh ios
device="$(xcrun simctl create 'ProjectClash Idle Lab [local]' com.apple.CoreSimulator.SimDeviceType.iPhone-16-Pro com.apple.CoreSimulator.SimRuntime.iOS-26-5)"
printf '%s\n' "$device" >simid
cleanup_lab() {
 xcrun simctl shutdown "$device" >/dev/null 2>&1 || true
 if xcrun simctl delete "$device"; then rm -f simid; fi
}
trap cleanup_lab EXIT
xcrun simctl boot "$device"
xcrun simctl bootstatus "$device" >/dev/null
if [[ $# == 0 ]]; then set -- stress warm; fi
for mode in "$@"; do
 echo "Running $mode"
 python3 run.py ios "$mode" ${NO_STUN:+nostun}
done
