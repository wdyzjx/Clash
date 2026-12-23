# Local iOS wake traces

The primary series use the Go kernel from [ProjectClash/Clash PR 23](https://github.com/ProjectClash/Clash/pull/23) at commit `114543b`. This package adds optional instrumentation to the [simulator rig](https://github.com/wdyzjx/Clash/tree/ce92aa8df62f82264ca3e0f2c8bbcf969479218b). The client and the test peer share one simulator process. The control server, DERP and STUN run on the Mac. No device login or VPN is involved.

## Findings

**[Cycle 1 in gaps.csv](gaps.csv)** reached the first client netmap at 26.0 ms and DERP at 41.9 ms. At 44.1 ms the peer selected only the previous UDP port. The retry timer fired at 5331.4 ms. The peer chose the current port on retry and TCP echo completed at 5333.0 ms.

| Simulator run | Echoes over 5 s | Median echo |
| --- | ---: | ---: |
| [150 ms after release](confirm.csv) | 14/50 | 34.88 ms |
| [Alternating gaps](gaps.csv), 150 ms | 4/16 | 34.52 ms |
| [Alternating gaps](gaps.csv), 8 s | 0/16 | 34.66 ms |
| [Direct UDP disabled in test build](relay.csv) | 0/50 | 3032.46 ms |
| [300 s idle timeout](full.csv), one wake | 0/1 | 37.02 ms |

In confirm.csv, all 14 slow wakes and none of the 36 faster wakes had a trusted, prior-port-only first reply. In gaps.csv cycle 15 the peer also tried the previous port, but sent via DERP in parallel. The client received the DERP response and echoed in 38 ms.

## Files

- confirm.csv has 50 wakes with 1 s idle, a 100 ms sweep and 150 ms sleep after observing both control and relay counts drop.
- gaps.csv uses the same idle settings, with the post-release delay in the order 150 ms, 8 s, 8 s, 150 ms repeated eight times. See cycle 1 for the slow wake and cycle 15 for a dual-path reply. The sleep occurs before the dial timer starts. It is an experimental variable.
- full.csv has one 300 s idle, 10 s sweep wake immediately after detecting release.
- relay.csv has 50 wakes with the iOS debug stub set to true in a temporary copy, disabling direct UDP. The [iOS stub](https://github.com/MetaCubeX/tailscale/blob/ff0ecd81818198276db45f60d6912b4ef518fac4/wgengine/magicsock/debugknobs_stubs.go#L15-L23) ignores `TS_DEBUG_ALWAYS_USE_DERP`. This diagnostic also changes network startup, so its total time is not a clean estimate of the cost of DERP.
- Two preliminary 50-wake series are included separately. trace-run.csv has event timing only. paths.csv adds port comparison against the last distinct bindings. These pilot runs identified the question to test in confirm.csv.

The [trace hooks](../lab/trace.py) match the confirm and gaps runs. Full and relay were run with earlier probes. Relay omits the trust and UDP write markers. Full and relay compare to the previous distinct ports, while confirm and gaps rotate on each wake. Do not pool the runs.

## Reading traces

Times are microseconds on one monotonic clock relative to each dial. Control poll marks the streaming poll log. Netmap marks receipt, and derp_connected marks the DERP server-info notification. These activities overlap. Log timestamps and selection/write markers are observations inside a process, not packet captures. The clock stops after a TCP echo by IP, excluding DNS and HTTP.

Only the simulated client initiates handshakes in these trials. For its first initiation, the probe records bound UDP ports in memory. It compares the peer's selected destination port with the current and prior ports in the same address family. No port, address or packet data is exported. Prior means the port matches the previous binding and differs from the current one. UDP write without an error does not guarantee delivery. The trace cannot identify a physical packet loss point. A trust marker is recorded at selection, under the endpoint lock. A peer can also try UDP and DERP together.

## Reproduce

Tested on Apple Silicon with Go 1.27.1, Python 3, Xcode 27.3, iOS 26.5 Simulator and macOS `sandbox-exec`. Run from the repository root in a fresh checkout, in a path without spaces. No device, signing or tailnet account is required.

```bash
set -eo pipefail
git init -q Clash
git -C Clash fetch --depth=1 https://github.com/ProjectClash/Clash.git refs/pull/23/head
git -C Clash checkout --detach 114543b5bc9d7ee06438ab261f0e2213613f4a44
export CLASH_DIR="$PWD/Clash"
(cd "$CLASH_DIR/bind/clash" && GOTOOLCHAIN=local go mod download)
(cd lab/control && GOTOOLCHAIN=local go mod download)
bash lab/test.sh
TRACE=1 bash lab/simulator.sh stress > confirm.log 2>&1
TRACE=1 LAB_GAPS=1 bash lab/simulator.sh stress > gaps.log 2>&1
TRACE=1 LAB_DERP_ONLY=1 bash lab/simulator.sh stress > relay.log 2>&1
TRACE=1 bash lab/simulator.sh full > full.log 2>&1
```

Check the final PASS marker, then read the `PHASE` and `GAP` lines. Each PHASE row gives the cycle, elapsed microseconds, side and event. In gaps.log each GAP row gives the cycle, planned sleep in ms and actual sleep in microseconds. Keep raw logs private. The simulation uses accelerated timings and local paths, and some simulator runs overlapped. It provides no estimate of the probability of slow application requests, radio wakeups or battery usage on a phone.
