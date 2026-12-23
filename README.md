# Tailscale idle sessions on iOS Simulator

Standalone reproducer for [ProjectClash/Clash#23](https://github.com/ProjectClash/Clash/pull/23) at [114543b](https://github.com/ProjectClash/Clash/commit/114543b5bc9d7ee06438ab261f0e2213613f4a44). A Go overlay exposes the SDK sweep. The adapter and parser come from the PR.

[Wake traces and reproduction steps](traces/README.md) cover the handshake retry and both UDP and DERP reply paths.

## Reproduce

Tested on Apple Silicon with Go 1.27.1, Python 3, Xcode 27.3, iOS 26.5 Simulator and macOS `sandbox-exec`. Run from a fresh copy of this directory in a path without spaces. No device, signing or tailnet account is required.

```bash
set -eo pipefail
git init -q Clash
git -C Clash fetch --depth=1 https://github.com/ProjectClash/Clash.git refs/pull/23/head
git -C Clash checkout --detach 114543b5bc9d7ee06438ab261f0e2213613f4a44
export CLASH_DIR="$PWD/Clash"
(cd "$CLASH_DIR/bind/clash" && GOTOOLCHAIN=local go mod download)
(cd lab/control && GOTOOLCHAIN=local go mod download)
bash lab/test.sh
bash lab/simulator.sh stress warm 2>&1 | tee run.log
python3 summarize.py < run.log
```

Only setup requires downloads. The runner creates and deletes its own temporary simulator. To share counters without paths or logs, use `python3 summarize.py --samples < run.log > new-samples.txt`. For the five-minute timeout and 10 s sweep, run `bash lab/simulator.sh full` separately.

## Measurements

| Pair | Mode | Median, ms | p95, ms | >5 s | Footprint, MiB | Resting threads | Resting goroutines | GC cycles |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| A | Recreate | 35.45 | 5348.86 | 18/50 | 23.42 → 23.62 | 9 | 106 | 386 |
| A | Warm | 1.35 | 1.62 | 0/50 | 22.69 → 23.58 | 9 | 210 | 5 |
| B | Recreate | 32.30 | 5219.37 | 12/50 | 23.77 → 23.81 | 9 | 106 | 375 |
| B | Warm | 1.33 | 1.79 | 0/50 | 22.88 → 23.97 | 9 | 210 | 4 |

Each pair ran Recreate first and Warm second, with a fresh process per mode. After one warm-up, each mode opened 50 new TCP connections. A host process served testcontrol, DERP and STUN on loopback. The runner set `TS_DEBUG_ALWAYS_USE_DERP=true`, but the pinned [iOS stub](https://github.com/MetaCubeX/tailscale/blob/ff0ecd81818198276db45f60d6912b4ef518fac4/wgengine/magicsock/debugknobs_stubs.go#L15-L23) always returns false. Direct UDP remained available in both pairs. Each test used temporary identities and verified two registered nodes, a stable client IP and the expected stream counts.

- **Recreate** used a 1 s idle timeout and 100 ms sweep. After closing TCP, the harness waited for control and relay counts to fall from two to one, then waited another 150 ms.
- **Warm** omitted the timeout with the same sweep. After 1.1 s both counts had to remain at two. It then waited 150 ms.

Timing spans `DialContext` to a four-byte echo by IP, including the peer's address report. It excludes DNS and HTTP. The 8 s I/O deadline starts after dial. Individual handshakes were not traced.

Footprint compares resting medians for cycles 1–10 and 41–50. The peer shares the client process. Polling and total run times differ, so GC counts cannot isolate restart costs. These short foreground runs cannot establish leak freedom, real network latency or battery savings.

<details>
<summary>Sample format and statistics</summary>

Run `python3 summarize.py < samples-A.txt` or substitute `samples-B.txt`. Each SAMPLE row records mode, cycle, phase, echo ms, Mach footprint bytes, resident bytes, native threads, Go goroutines, heap bytes and cumulative GC cycles. Echo statistics use active rows once, with nearest-rank p95. Cycle zero is the resting baseline. Final samples follow a five-second wait and one explicit GC respectively. GC deltas use resting cycles 0 and 50.

</details>
