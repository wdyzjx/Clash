from pathlib import Path
import os,subprocess,sys,tempfile
d=Path(__file__).resolve().parent
e=dict(os.environ)
for k in list(e):
 if k.lower().endswith('_proxy') or k.startswith('TS_'):e.pop(k)
flags={'TS_DISABLE_PORTMAPPER':'true','TS_DEBUG_ALWAYS_USE_DERP':'true','TS_NO_LOGS_NO_SUPPORT':'true','NO_PROXY':'*'}
if 'ios' not in sys.argv:flags.pop('TS_DEBUG_ALWAYS_USE_DERP')
e.update(flags)
if 'nostun' not in sys.argv:e['CHECK_STUN']='1'
else:e.pop('CHECK_STUN',None)
with tempfile.TemporaryDirectory(dir=d) as dr:
 e['HOME']=e['TMPDIR']=dr
 sandbox=['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network-outbound)(allow network-outbound (remote ip "localhost:*"))']
 ctl=subprocess.Popen(sandbox+[str(d/'control/testsrv')],cwd=dr,stdin=subprocess.PIPE,stdout=subprocess.PIPE,env=e,text=True)
 try:
  url=ctl.stdout.readline().strip()
  assert url.startswith("http://127.0.0.1:")
  if 'ios' in sys.argv:
   e.pop('HOME');e.pop('TMPDIR')
   e.update({'SIMCTL_CHILD_'+k:v for k,v in flags.items()})
   cmd=['xcrun','simctl','spawn',(d/'simid').read_text().strip(),str(d/'idle-ios'),url]
  else:
   cmd=sandbox+[str(d/'idle-mac'),url]
  mode=next((m for m in ('stress','warm','full','off','udp','dns') if m in sys.argv),'fast')
  result=subprocess.run(cmd+[mode],env=e,timeout=750 if mode in ('stress','warm','full') else 100,cwd=dr)
  sys.exit(result.returncode)
 finally:
  ctl.stdin.close()
  ctl.wait(8)
