# CUT unsigned desktop build packaging

Build a Windows x64 development portable ZIP and optional per-user NSIS installer, or a macOS Intel/Apple Silicon unsigned `.app` ZIP. Source and UI are checked before/after compilation, binary architectures are checked, and packaged files verified against actual archived byte hashes. It requires the reviewed CUT and Suite-Format sibling layout, Go workfile, separately installed Go, and for Windows installer, NSIS. It never includes FFmpeg/ffprobe, no paid API, no system-wide installer or background startup. Install only a fresh development copy; uninstall removes explicitly installed files, not your separate project workspace. Target runtime and signing remain separate. Linux is a development host only.

Usage: `python packaging/build_desktop.py --target windows-amd64 --go /absolute/path/to/go --out /new/output/path --makensis /absolute/path/to/makensis --nsis-dir /path/to/nsis/resources`. macOS `--target macos-arm64` or `macos-amd64`, omit NSIS flags. Go compiler and local FFmpeg/ffprobe required for running; licenses included. Do not distribute before final integrated QA and release permission.

## Engineering smoke (Dec 31)

An exact frozen baseline source assembly (verified archive hash list recorded in build manifests) was cross-compiled using Go 1.27.5 and previously provisioned NSIS 3.11. Windows actual GUI launcher and host PE x64, NSIS installer PE with actual payload; Apple Silicon app ZIP with arm64 executable and valid `Info.plist`. Windows portable archive 20 members, Mac app archive 21; CRC and all manifest hashes match. No codec binaries included. Baseline these builds covered did **not yet implement Quit, visuals, portable bundle UI, extra audio and captions**; packaging smoke artifacts are private and superseded by the next integrated candidate. Do not use these for actual release. Windows/macOS hardware/installer launch, code signing/notarization, and installed media dependencies were not tested. The app's development helper local launch was separately tested on Linux.

- Windows portable ZIP SHA256 `38517ab3466b5b2d21670258f234ecb759311909c9a77d12d05247b96a6d2668`
- Windows installer SHA256 `a27730add2594636ff09f2b5fb570ef7af31c04c04a3ff1583a3d0fa8149d3b7`
- Apple Silicon app ZIP SHA256 `285587b6109ac29ff966d83adc3a9ec361997229014c9e683379ef67da823cd9`


## Provenance and font notices before packaging

Desktop source inventory includes every exact approved production Go-embedded
font, font notice and internal room asset (Trim, Effects, Linked edit and the
private stopped lab when actually present), in addition to the ordinary UI,
Go and packaging sources. Unknown, wildcard, missing, linked, malformed or
unreviewed embedded paths halt the build instead of falling outside its
source-change check. Bundled font bytes and complete original notice texts
are compared against their reviewed digests. The current one-face build and
the four-face private development source have separate exact inventories;
this does not add fonts or enable private features on the public build.

The public original Sans file is byte-identical to the existing private
qualified face. Its original full upstream notice, including the Arev text,
is retained alongside the earlier distribution notice. These exact known
notices are copied verbatim under licenses/captions/ in the desktop payload;
THIRD-PARTY-NOTICES.txt names the bundled faces and lists notice file hashes.
Existing Go, Suite-Format and CUT notices remain separately included. No
FFmpeg/ffprobe binaries are added to the package.

Run bounded provenance tests without compiling, installing or signing:

    PYTHONDONTWRITEBYTECODE=1 python -m unittest discover -s packaging -p 'test_desktop_provenance.py'

They verify deterministic inventory, actual embedded asset mutation
detection, exact notice copies and hashes, ZIP CRC and explicit NSIS
install/uninstall file lists using only disposable notice payloads; unknown,
missing, empty, linked, altered-font and altered-notice cases refuse.
This is a source/packaging correction, not a native installer acceptance
result, and does not turn on any experimental editor or add shortcuts.

## Explicit unsigned experimental Windows build-only qualification

Ordinary packaging and the separate previous Trim-only qualification remain
unchanged. Third opt-in `--include-windows-experimental-shortcuts` produces
clearly named **UNSIGNED-EXPERIMENTAL** ZIP/setup artifacts and the ordinary
shortcut plus separate Trim, Effects and Linked shortcuts. Each passes just
one explicit pilot flag; none is default. The existing per-user no-overwrite
installer retains its exact install folder, `RequestExecutionLevel user` and
explicit uninstallation inventory, and experimental mode additionally
refuses already existing owned shortcut names or uninstall registration.
Experimental room startup and standard-user/media policies are unchanged.

Owner-only public manual `windows-experimental-build` dispatch selects only
the new independent build-only job; no installed gate, media-tool downloads,
account/elevation changes, system install, signing or release. Use existing
pinned Go 1.27.5 and preinstalled NSIS 3.11 / 7-Zip 25.01 from Windows known
Program Files roots. Missing/mismatched tools cause refusal; no substitute
or package bootstrap. The explicit local Linux rehearsal uses already reviewed
local tool snapshots only and remains a cross-build. No generated setup,
uninstaller, launcher or host is executed.

The verifier checks clean exact tracked source and unchanged tool hashes,
compile-only shortcut modes (1 ordinary, 2 Trim-only, 4 experimental), exact
ZIP allowlist/CRC/digests, source UI/license copies, pinned embedded font and
notice provenance, unsigned PE machine/subsystem and the compiled NSIS
`asInvoker` marker. Independently list and extract NSIS as inert data to a
fresh temporary directory; all payload bytes must equal the ZIP and three
fixed NSIS internal resources must match the local NSIS resources. The x86
NSIS wrapper carries actual x64 host and launcher. The verbatim NSIS 3.11-1
Debian distribution notice (including contributor licenses/LZMA exception)
is hash-pinned alongside CUT, Suite, Go and caption font licenses. This is
not a distribution certification. No FFmpeg/ffprobe binaries or user/project
files are included. Successful CI retains only exact named candidate ZIP and
setup, SHA256SUMS and sanitized build-only receipt for three days; not released.

Tests: `python -B -s -m unittest discover -s packaging -p test_desktop_provenance.py -v`
and `python -B -s -m unittest discover -s qa/windows -p test_experimental_build_only.py -v`.
Local explicit verifier: `qa/windows/qualify_experimental_build.py --local-rehearsal --go ... --nsis ... --nsisdir ... --seven ... --out <fresh ordinary path> --commit <exact clean SHA>`.

**Separate installed standard-user acceptance remains required.** The prior
hosted installed gate refused elevated runner before install; do not bypass.
With separately approved clean native x64 Windows VM and genuine standard
non-elevated non-admin user, verify exact source/build hashes, pristine app
and pilot folders, pinned Gyan archive and matching local tools, ordinary
entry and each explicit shortcut separately, dialogs, trim/grade/paired
export, cancel/stale scope, quit/reopen and unchanged original/previous
output/other rooms. The existing installed Trim fixture cannot certify
Effects/Linked startup or shortcut execution. Don't use valuable existing
profiles or alter accounts/permissions. Signing, physical devices, actual
installed UI, hardware acceleration, UHD240 and long projects unqualified.
