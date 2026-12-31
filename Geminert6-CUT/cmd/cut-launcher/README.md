# CUT desktop bootstrap (development)

The foreground desktop launcher locates the adjacent real `cutdesk` (`cutdesk.exe` on Windows) and UI files, starts its private local editor using the current user's project directory, receives its single local startup address and opens a normal application window when available. Windows prefers the existing installed Edge app mode with system default-browser fallback. macOS uses the default browser; no WKWebView/native shell claim. Linux is a development test host, not a consumer target. External local FFmpeg/ffprobe remain required, not bundled or downloaded automatically. Source has no cloud API dependency. User-owned media and projects are separate from the extracted app.

Do not treat the development launcher as a signed native release. The CUT host's explicit Quit/editor shutdown action must be completed and verified before distribution. The launcher waits for the host; on Unix a local interrupt requests graceful shutdown. On Windows the user must quit through the editor; Windows close/lifecycle requires native testing. The packaged launcher alone is not a Windows installer or a notarized Mac app. Windows default project collection under LocalAppData; macOS under user's application support. Development overrides `--host`, `--ui-dir`, `--workspace`, `--ffmpeg`, `--ffprobe`.

## Actual verification (Dec 31)

- Go 1.27.5, race/vet pass and plain readiness contract tests.
- **Actual host integration**: built current real CUT host; started new disposable fresh project collection via launcher; open callback used actual local server with normal cookie/redirect handling, obtained CUT UI HTML and app.js response; Linux development interrupt graceful shutdown returned success. Test `CUT_TEST_HOST=/path/to/build CUT_TEST_UI=/path/to/ui go test -race -v ./cmd/cut-launcher`. This verifies local launch, not Windows/Mac visual navigation. No browser account or user data was accessed.
- Cross-build Windows amd64 GUI PE and Apple Silicon arm64 Mach-O checked actual file formats successfully. Neither target executable was run on its target device; no installer, native WebView shell or signing claim. Do not distribute until combined independent media/UI QA and target runtime gate are reviewed.

### Quit follow-up

The later visuals/Quit host checkpoint was built and tested with this launcher, an actual normal local HTTP session, current project receipt and explicit Quit action. The host replied success and the foreground launcher exited gracefully (three tests including actual startup+interrupt and actual Quit, all race/vet passed). This is cloud development runtime evidence only; Windows/macOS target-device install and launch remain unqualified.
