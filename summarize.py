#!/usr/bin/env python3
"""Read stress + warm stdout. Emit only numeric counters and fixed labels."""
import json
import math
import re
import statistics
import sys

MODES = ('stress', 'warm')
rows = {mode: {} for mode in MODES}
passed = []
safe = []
for line in sys.stdin:
    line = line.rstrip('\r\n')
    if line in ('PASS stress', 'PASS warm'):
        passed.append(line.split()[1])
        safe.append(line)
    if not line.startswith('SAMPLE '):
        continue
    if not re.fullmatch(r'SAMPLE (stress|warm) [0-9]+ (active|rest|settled|gc) [0-9]+\.[0-9]{3}(?: [0-9]+){6}', line):
        sys.exit('Invalid measurement row')
    safe.append(line)
    _, mode, index, phase, ms, *counters = line.split()
    key = (int(index), phase)
    if key in rows[mode]:
        sys.exit('Duplicate measurement row')
    rows[mode][key] = (float(ms), *map(int, counters))

def summarize(data):
    wanted = {(0, 'rest'), (50, 'settled'), (50, 'gc')}
    wanted.update((i, phase) for phase in ('active', 'rest') for i in range(1, 51))
    if set(data) != wanted:
        sys.exit('Incomplete measurement run')
    rests = [data[i, 'rest'] for i in range(1, 51)]
    active = [data[i, 'active'] for i in range(1, 51)]
    times = [r[0] for r in active]
    if times != [r[0] for r in rests]:
        sys.exit('Mismatched pair')
    def report(vals):
        return dict(first10_median=statistics.median(vals[:10]), last10_median=statistics.median(vals[-10:]),
                    min=min(vals), max=max(vals))
    result = dict(echo_ms=dict(n=len(times), median=statistics.median(times),
                              p95=sorted(times)[math.ceil(.95*len(times))-1],
                              max=max(times), above_1000ms=sum(t>1000 for t in times),
                              above_5000ms=sum(t>5000 for t in times)))
    for j, key in enumerate(['footprint_bytes','resident_bytes','threads','goroutines','heap_bytes','gc_count'], 1):
        result[key] = dict(active=report([r[j] for r in active]), rest=report([r[j] for r in rests]),
                           initial=data[0,'rest'][j], settled=data[50,'settled'][j], gc=data[50,'gc'][j])
    return result

if sorted(passed) != sorted(MODES):
    sys.exit('Expected one complete run per mode')
results = {mode: summarize(rows[mode]) for mode in MODES}
if sys.argv[1:] == ['--samples']:
    print('\n'.join(safe))
else:
    print(json.dumps(results, indent=2))
