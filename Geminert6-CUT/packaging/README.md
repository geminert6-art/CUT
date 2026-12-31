# CUT unsigned desktop build packaging

Build a Windows x64 development portable ZIP and optional per-user NSIS installer, or a macOS Intel/Apple Silicon unsigned `.app` ZIP. Source and UI are checked before/after compilation, binary architectures are checked, and packaged files verified against actual archived byte hashes. It requires the reviewed CUT and Suite-Format sibling layout, Go workfile, separately installed Go, and for Windows installer, NSIS. It never includes FFmpeg/ffprobe, no paid API, no system-wide installer or background startup. Install only a fresh development copy; uninstall removes explicitly installed files, not your separate project workspace. Target runtime and signing remain separate. Linux is a development host only.

Usage: `python packaging/build_desktop.py --target windows-amd64 --go /absolute/path/to/go --out /new/output/path --makensis /absolute/path/to/makensis --nsis-dir /path/to/nsis/resources`. macOS `--target macos-arm64` or `macos-amd64`, omit NSIS flags. Go compiler and local FFmpeg/ffprobe required for running; licenses included. Do not distribute before final integrated QA and release permission.

## Engineering smoke (Dec 31)

An exact frozen baseline source assembly (verified archive hash list recorded in build manifests) was cross-compiled using Go 1.27.5 and previously provisioned NSIS 3.11. Windows actual GUI launcher and host PE x64, NSIS installer PE with actual payload; Apple Silicon app ZIP with arm64 executable and valid `Info.plist`. Windows portable archive 20 members, Mac app archive 21; CRC and all manifest hashes match. No codec binaries included. Baseline these builds covered did **not yet implement Quit, visuals, portable bundle UI, extra audio and captions**; packaging smoke artifacts are private and superseded by the next integrated candidate. Do not use these for actual release. Windows/macOS hardware/installer launch, code signing/notarization, and installed media dependencies were not tested. The app's development helper local launch was separately tested on Linux.

- Windows portable ZIP SHA256 `38517ab3466b5b2d21670258f234ecb759311909c9a77d12d05247b96a6d2668`
- Windows installer SHA256 `a27730add2594636ff09f2b5fb570ef7af31c04c04a3ff1583a3d0fa8149d3b7`
- Apple Silicon app ZIP SHA256 `285587b6109ac29ff966d83adc3a9ec361997229014c9e683379ef67da823cd9`
