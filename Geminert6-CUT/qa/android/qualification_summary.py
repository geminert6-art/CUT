#!/usr/bin/env python3
"""Accept only the actual CUT NativeQualification result; no logcat/PII output."""
import argparse,json,re,sys
from pathlib import Path
REQUIRED=(
 'app-private journal init',
 'fully decoded silent.mp4 and autosaved original',
 'fully decoded tone.mp4 and autosaved original',
 'trim/split/reorder/gain/autosave/restart',
 'actual AVC + AAC native transcode, mux and independent frame/audio verification',
 'native portable .g6project write and import',
 'MainActivity launch',
 'native qualification. Manual SAF, accessibility and real device hardware matrix remain required.',
)
def summarize(raw:str, exit_code:int)->dict:
    # Instrumentation can split stream lines or add an INSTRUMENTATION prefix;
    # require exact individual expected marker text and final result code.
    found=set()
    for line in raw.splitlines():
        line=line.strip()
        line=re.sub(r'^INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*','',line)
        if line.startswith('PASS '):found.add(line[5:])
    codes=re.findall(r'^INSTRUMENTATION_CODE:\s*(-?\d+)\s*$',raw,re.M)
    failed=bool(re.search(r'(?:^|\n)(?:INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*)?\s*FAIL\b|INSTRUMENTATION_FAILED|INSTRUMENTATION_ABORTED',raw,re.M))
    results={name:('passed' if name in found else 'not-observed') for name in REQUIRED}
    return {'scope':'CUT actual disposable Android emulator instrumentation; not real device certification',
            'instrumentExit':exit_code,'resultCode':codes[-1] if len(codes)==1 else None,
            'checks':results,'explicitFailure':failed,
            'passed':exit_code==0 and codes==['-1'] and not failed and all(v=='passed' for v in results.values())}
def main():
    p=argparse.ArgumentParser();p.add_argument('--log',type=Path,required=True);p.add_argument('--exit-code',type=int,required=True);p.add_argument('--out',type=Path,required=True);a=p.parse_args()
    if not a.log.is_file() or a.log.stat().st_size>4<<20:raise SystemExit('Missing or oversized instrumentation output')
    data=summarize(a.log.read_text(encoding='utf-8',errors='replace'),a.exit_code)
    with a.out.open('x',encoding='utf-8') as f:json.dump(data,f,sort_keys=True,indent=2);f.write('\n')
    print(json.dumps(data,sort_keys=True));return 0 if data['passed'] else 1
if __name__=='__main__':sys.exit(main())
