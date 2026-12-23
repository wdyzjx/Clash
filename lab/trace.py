"""Build instrumentation in a temporary directory, never in the module cache."""
from pathlib import Path
import json
import os
import shutil
import subprocess
import sys

lab = Path(__file__).resolve().parent
tmp = Path(sys.argv[1])
core = Path.cwd().parents[1]
ts = Path(subprocess.check_output(
    ["go", "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", "github.com/metacubex/tailscale"],
    text=True).strip())
# Go forbids overlays below GOMODCACHE. Use a disposable copy of the pinned module.
local = tmp / "tailscale"
shutil.copytree(ts, local, copy_function=shutil.copyfile)
for directory, _, _ in os.walk(local):
    os.chmod(directory, 0o700)
ts = local
shutil.copyfile("go.mod", tmp / "trace.mod")
shutil.copyfile("go.sum", tmp / "trace.sum")
subprocess.run(["go", "mod", "edit", "-modfile=" + str(tmp / "trace.mod"),
                "-replace=github.com/metacubex/tailscale=" + str(local)], check=True)
overlay = json.loads((lab / "overlay.json").read_text())
files = overlay["Replace"]
out = core / "adapter/outbound"
assert not (out / "lab_trace.go").exists()
files[str(out / "lab_trace.go")] = str(lab / "trace.go")


def patch(source, changes):
    text = source.read_text()
    for old, new in changes:
        if text.count(old) != 1:
            sys.exit(f"Expected exactly one instrumentation point in {source.name}: {old}")
        text = text.replace(old, new)
    target = tmp / source.name
    target.write_text(text)
    return str(target)


adapter = out / "tailscale.go"
changes = [
    ('log.Debugln("[Tailscale](%s) %s", option.Name, fmt.Sprintf(format, args...))',
     'labLog("client", format, args...)'),
]
for anchor, label in [
    ("if err := t.server.Start(); err != nil {", "tsnet_start"),
    ("t.serverStarted = true", "tsnet_started"),
    ("netStack, err := session.server.Netstack(ctx)", "netstack_wait"),
    ("v4, v6 := session.server.TailscaleIPs()\n\toptions := t.DialOptions()", "netstack_ready"),
    ("tcpConn, err := netStack.DialContextTCPWithBind(ctx, src, dst)", "tcp_begin"),
    ("return tcpConn, nil", "tcp_connected"),
]:
    changes.append((anchor, f'labMark("client", "{label}")\n{anchor}'))
files[str(adapter)] = patch(adapter, changes)

mag = ts / "wgengine/magicsock"
files[str(mag / "lab_paths.go")] = str(lab / "paths.go")
route = 'var err error\n\tif udpAddr.ap.IsValid() {\n\t\t_, err = de.c.sendUDPBatch(udpAddr, buffs, offset)'
files[str(mag / "endpoint.go")] = patch(mag / "endpoint.go", [
    ("udpAddr, derpAddr, startWGPing := de.addrForSendLocked(now)",
     "udpAddr, derpAddr, startWGPing := de.addrForSendLocked(now)\n"
     "for _, b := range buffs { if labIsResponse(b[offset:]) { "
     'if udpAddr.ap.IsValid() && !now.After(de.trustBestAddrUntil) { de.c.logf("lab-trusted-udp") }'
     ' else { de.c.logf("lab-no-trusted-udp") } } }'),
    (route, 'for _, b := range buffs { de.c.labRoute(b[offset:], udpAddr.ap, derpAddr.IsValid()) }\n\t' + route +
     '\nfor _, b := range buffs { if labIsResponse(b[offset:]) { '
     'if err == nil { de.c.logf("lab-udp-write-ok") } else { de.c.logf("lab-udp-write-err") } } }')
])


def mark(buf, direction, transport="relay"):
    return f"""
    if looksLikeInitiationMsg({buf}) {{
        c.logf("lab-{transport}-{direction}-init")
    }} else if labIsResponse({buf}) {{
        c.logf("lab-{transport}-{direction}-resp")
    }}
    """


files[str(mag / "magicsock.go")] = patch(mag / "magicsock.go", [
    ("size = len(b)\n\n\tvar geneve", mark("b", "recv", "udp") + "size = len(b)\n\n\tvar geneve")
])
if os.getenv("LAB_DERP_ONLY") == "1":
    stub = mag / "debugknobs_stubs.go"
    files[str(stub)] = patch(stub, [
        ("func debugAlwaysDERP() bool            { return false }",
         "func debugAlwaysDERP() bool            { return true }")
    ])

relay = mag / "derp.go"
send = 'err := dc.Send(wr.pubKey, wr.b)'
files[str(relay)] = patch(relay, [
    ('pkt = m', 'pkt = m\n' + mark('m.Data', 'recv')),
    (send, mark('wr.b', 'send') + send + '\nif err != nil { c.logf("lab-relay-send-error") }'),
])
(tmp / "overlay.json").write_text(json.dumps(overlay))
main = patch(lab / "idle.go", [
    ('"github.com/ProjectClash/Clash/adapter"', '"github.com/ProjectClash/Clash/adapter"\n"github.com/ProjectClash/Clash/adapter/outbound"'),
    ('Logf: discard, UserLogf: discard', 'Logf: outbound.LabPeerLog, UserLogf: discard'),
    ('t := time.Now()\n\t\t\tnext, addr := tcp()', 'outbound.LabStart()\n\t\t\tnext, addr := tcp()'),
    ('ms := float64(time.Since(t).Microseconds()) / 1000', 'ms := outbound.LabFinish(i)'),
])

source = Path(main)
s = source.read_text()
s = s.replace("c2, id2 := tcp()\n\t\tmust(c2.Close())\n\t\tif id != id2", "outbound.LabStart()\n\t\tc2, id2 := tcp()\n\t\toutbound.LabFinish(1)\n\t\tmust(c2.Close())\n\t\tif id != id2", 1)
source.write_text(s)

# ABBA ordering balances which gap comes first within each pair.
if os.getenv("LAB_GAPS") == "1":
    source = Path(main)
    s = source.read_text().replace('"runtime"', '')
    start = s.index("if mode == \"stress\" || mode == \"warm\" {")
    end = s.index('if mode == "full" {', start)
    s = s[:start] + """
    if mode == "stress" {
        must(c.Close())
        for i := 1; i <= 32; i++ {
            idle(false)
            pause := 150*time.Millisecond
            if i%4 == 2 || i%4 == 3 { pause = 8*time.Second }
            begin := time.Now()
            time.Sleep(pause)
            elapsed := time.Since(begin)
            outbound.LabStart()
            next, addr := tcp()
            outbound.LabFinish(i)
            if addr != id { panic("identity changed") }
            verify("active", 2, 2)
            must(next.Close())
            fmt.Printf("GAP %d %d %d\\n", i, pause.Milliseconds(), elapsed.Microseconds())
        }
        must(p.Close())
        verify("after Close", 2, 1)
        fmt.Println("PASS gaps")
        return
    }
    """ + s[end:]
    source.write_text(s)
