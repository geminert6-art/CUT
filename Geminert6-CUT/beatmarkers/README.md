# CUT candidate beat markers

`cut-onset-analytic-v1` analyzes the user's already selected, normalized local
PCM source. It uses an original fixed-point multiband amplitude detector, not
a remote speech/music service, downloaded model, or protected recording. It
works on quiet audio, music, speech or sound effects without identifying them.
**Markers are candidate onsets** that an editor can inspect, snap to, delete,
or move. They are not guaranteed musical beats or perfect automatic syncing.

```go
out, err := beatmarkers.Analyze(ctx, selectedPCMReader, selectedSamplePairs,
    beatmarkers.Options{
        SensitivityPermille: 600,
        MinSeparationSamples: 4800,
        MaxMarkers: 20000,
    })
```

The reader supplies exactly the requested count of signed 16-bit stereo
little-endian pairs at 48,000 Hz, with EOF immediately afterward. All options
shown are defaults when zero. The allowed sensitivity is 100..1000, where
higher admits weaker events. Separation allows 2,880..48,000 samples (60 ms
to 1 s), and marker count 1..100,000. Analyze validates the full selected input,
returns the exact number of presented samples, and does not publish partial
results on truncation, malformed streams, cancellation or I/O error.
The reader is intentionally synchronous: caller owns any source closing,
deadline and cancellation of a blocked OS read. The analyzer checks context
between read blocks.

Each marker's sample is an integer relative to the selection start. It locates
the strongest stereo first-difference sample within the 10 ms window accepted
by the onset estimator; this is a candidate attack location, not sub-millisecond
certainty about a musical downbeat. Map sample-relative markers to the editor's
source/timeline rational clock (including clip trim and retiming) explicitly.
For source onset analysis, feed the selected normalized source before rendered
gain, pan or spatial processing. `ConfidencePermille` is a heuristic strength
indicator, not a measured statistical probability. `Truncated=true` means the
marker budget was exceeded, even though the input was fully read.

The optional `Tempo` field reports a single candidate BPM **only** when at least
six adjacent intervals (at least seven markers) provide sustained period
evidence, at least 85% of intervals agree overall, and at least 80% agree in
each temporal half. Median period must imply approximately 50..220 BPM, with
tolerance max(10 ms, 5%). This deliberately avoids inferring double/half time,
tempo for sparse clicks, or a false global grid when tempo materially changes.
Tempo is an estimate of the spacing pattern present, not necessarily musical
meter, time signature, or the user's desired edit grid. A caller should offer
manual adjustment of actual beats and subdivisions.

## Algorithm and resources

Per channel, first-order Q8 low-pass smoother states with coefficients 1/8
and 1/64 separate low, mid and high band estimates. Per 480-pair window,
each band's stereo RMS is compared with its strongest preceding 40 ms and
a 240-ms-scale adaptive average. A separate first-difference peak score catches
short impulses. The threshold tests use relative rises and a fixed minimum,
and nearby candidates obey an explicit refractory range. Stereo channels
contribute independent energy, so opposite-phase audio does not disappear.
A terminal partial window uses the full-window denominator to avoid inflating
a steady-state tail into a spurious attack. It can still catch a real last-sample
impulse through the peak detector. A sudden selection boundary may itself be an
onset; steady background noise, phase, spectral changes and complicated music
can still yield false positives or missed attacks. There is no proprietary
learned beat detector or beat tracking across ambiguous variations.

No full-duration audio array, file write, subprocess, network call or user
data collection. Reading uses at most a 15,360-byte block and tiny filter state.
Marker storage is capped, and robust tempo estimation sorts at most one
interval per stored marker. All production sample/tempo calculations use
integer arithmetic. Maximum selected source length: 691,200,000 stereo pairs
(four hours), or 2,764,800,000 PCM bytes. This is a streaming **analysis** feature,
not a four-hour video-export certification.

The exact scope can be checked with:

```
go test -v ./beatmarkers
go test -race -cover ./beatmarkers
go test -run '^$' -bench '^BenchmarkMinutePCM$' -benchmem ./beatmarkers
CUT_TEST_LONG_BEATS=1 go test -v -run '^TestFourHourStreamingQualification$' ./beatmarkers
```

Synthetic fixtures cover quiet input, separate stereo/anti-phase transients,
stationary noise/continuous test tones, clicks on layered background, variable
period, exact sample bounds and tail, malformed/truncated/trailing input,
cancellation, odd-byte read chunk invariance, candidate budget/refractory,
and streaming durations. No copyrighted music fixtures are needed.

## Verified cloud results

Nine ordinary test groups passed under the race detector with 93.1% statement
coverage; vet passed. Twenty opposite-phase click candidates landed within
one sample at estimated 120 BPM. Fourteen attacks over synthetic stationary
tone and noise landed within three samples at approximately 90 BPM. A
materially changing tempo produced markers but no global estimate. The one
minute seeded-noise fixture produced 118 expected markers after reading all
2,880,000 pairs, with canonical result SHA-256
`f0cf9ce7643ff24a07df8a095b9793188b65d28a6cbf115a70e75a49ea018eda`.

The opt-in full four-hour streaming gate ran all 691,200,000 pairs
(2,764,800,000 PCM bytes). It returned 14,399 exact synthetic onset samples
and 60 BPM, with maximum read request 15,360 bytes. This took about 29.5 s
on the tested cloud Linux host. The minute benchmark allocated about 22 KB
per analysis. These are synthetic analysis measurements, not physical-device
disk or codec performance claims. Test binaries compiled successfully for
Windows x64 and Android ARM64; they were not executed on those OSes/devices.
