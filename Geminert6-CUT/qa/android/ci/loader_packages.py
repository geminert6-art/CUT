#!/usr/bin/env python3
"""Map only observed official emulator loader failures to fixed Ubuntu packages."""
import pathlib,re,sys
ALLOWED={'libX11.so.6':'libx11-6','libpulse.so.0':'libpulse0','libX11-xcb.so.1':'libx11-xcb1',
         'libxcb.so.1':'libxcb1','libGL.so.1':'libgl1','libxkbcommon.so.0':'libxkbcommon0'}
def packages(text,code):
    missing=set(re.findall(r'error while loading shared libraries:\s*(lib[A-Za-z0-9_.+\-]{1,64}\.so(?:\.[A-Za-z0-9_.+\-]{1,16})?):',text))
    return sorted({ALLOWED[v] for v in missing}) if code==127 and missing and all(v in ALLOWED for v in missing) else []
def main():
    p=pathlib.Path(sys.argv[2])
    if not p.is_file() or p.stat().st_size>4<<20:return 1
    values=packages(p.read_text(errors='replace'),int(sys.argv[1]))
    if not values:return 1
    print('\n'.join(values));return 0
if __name__=='__main__':sys.exit(main())
