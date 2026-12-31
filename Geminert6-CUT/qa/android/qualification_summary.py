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

# No raw text, host paths, test exception messages or arbitrary package
# manager error codes may leave the disposable private guest job.
FAILURE_RULES=(
 ("framework-signature-denied",r"does not have a signature matching (?:the )?target"),
 ("framework-caller-denied",r"not allowed because it.s not started from SHELL"),
 ("framework-hidden-api-denied",r"\bDISABLE_HIDDEN_API_CHECKS\b|Permission Denial.{0,200}disable hidden API checks"),
 ("framework-target-not-found",r"Unable to find instrumentation target package"),
 ("framework-target-no-code",r"Instrumentation target has no code"),
 ("install-test-only",r"\bINSTALL_FAILED_TEST_ONLY\b"),
 ("install-invalid-apk",r"\bINSTALL_FAILED_INVALID_APK\b|\bINSTALL_PARSE_FAILED_[A-Z_]+\b"),
 ("install-signature",r"\bINSTALL_FAILED_UPDATE_INCOMPATIBLE\b|\bINSTALL_FAILED_BAD_SIGNATURE\b|signature.{0,160}(?:does not match|does not have|not match|matching target)|not signed with (?:the )?same"),
 ("install-abi",r"\bINSTALL_FAILED_NO_MATCHING_ABIS\b"),
 ("install-storage",r"\bINSTALL_FAILED_INSUFFICIENT_STORAGE\b"),
 ("install-sdk",r"\bINSTALL_FAILED_OLDER_SDK\b|\bINSTALL_FAILED_NEWER_SDK\b"),
 ("install-version",r"\bINSTALL_FAILED_VERSION_DOWNGRADE\b"),
 ("install-dependency",r"\bINSTALL_FAILED_MISSING_SHARED_LIBRARY\b"),
 ("install-dexopt",r"\bINSTALL_FAILED_DEXOPT\b"),
 ("install-internal",r"\bINSTALL_FAILED_INTERNAL_ERROR\b"),
 ("framework-runner-not-found",r"Unable to find instrumentation info|No instrumentation found|instrumentation registration missing"),
 ("framework-permission-denied",r"Permission Denial.{0,200}instrumentation|not allowed.{0,200}instrumentation|instrumentation.{0,200}not allowed|SecurityException"),
 ("runtime-class-not-found",r"ClassNotFoundException|NoClassDefFoundError|VerifyError"),
 ("runtime-native-link",r"UnsatisfiedLinkError|dlopen failed"),
 ("framework-runner-instantiation",r"Unable to instantiate instrumentation|Unable to create instrumentation"),
 ("framework-runner-start",r"Unable to start instrumentation|Unable to start Instrumentation"),
 ("framework-process-crashed",r"Process crashed|shortMsg=Process crashed|FATAL EXCEPTION"),
 ("journal-private-entry",r"unsafe or unavailable private CUT entry|private fixture dir unavailable"),
 ("runtime-permission-denied",r"\bPermission denied\b|\bEACCES\b|\bOperation not permitted\b|\bEPERM\b"),
 ("runtime-read-only",r"Read-only file system|EROFS"),
 ("runtime-file-missing",r"No such file or directory|FileNotFoundException"),
 ("media-cancelled",r"(?m)^(?:INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*)?\s*FAIL native qualification: org\.geminert6\.cut\.NativeMedia\$Cancelled: Cancelled\s*$"),
 ("runtime-io",r"IOException"),
 ("framework-instrumentation-aborted",r"INSTRUMENTATION_ABORTED"),
 ("framework-instrumentation-failed",r"INSTRUMENTATION_FAILED"),
 ("native-assertion-failed",r"FAIL native qualification"),
)
NATIVE_IO_MESSAGES={
 'Import requires unrotated 1280 × 720 H.264 SDR Rec.709 limited-range video at 30 fps. Other profiles need conversion.':'media-video-profile',
 'Original audio needs mono or stereo AAC, 48 kHz.':'media-aac-profile',
 'Missing or oversized private media.':'media-private-source',
 'Decoder buffer unavailable.':'media-decoder-input',
 'Encrypted, partial or oversized media sample.':'media-packet-bounds',
 'Truncated media sample.':'media-packet-truncated',
 'Unqualified presentation range.':'media-packet-time-range',
 'Media packet limit.':'media-packet-limit',
 'Native decoder stalled.':'media-decoder-stalled',
 'Decoded dimensions differ.':'media-video-dimensions',
 'Decoded video is not on the zero-origin 30 fps presentation grid.':'media-video-pts-grid',
 'Decoder cannot deliver qualified 8-bit YUV frames.':'media-video-output-layout',
 'No decoded frames.':'media-video-empty',
 'Decoded duration does not match the source clock.':'media-video-duration',
 'Decoder delivered an unsupported PCM format.':'media-aac-pcm-format',
 'Invalid PCM buffer.':'media-aac-pcm-buffer',
 'Audio start not sample-aligned.':'media-aac-pts-origin',
 'Decoded audio timestamps discontinuous.':'media-aac-pts-gap',
 'Decoded audio exceeds 120 s profile.':'media-aac-size-limit',
 'Missing PCM buffer.':'media-aac-pcm-missing',
 'No decoded audio.':'media-aac-empty',
 'The selected file is not a qualified MP4 (FTYP header required).':'media-container-header',
 'Select a single video track and at most one audio track.':'media-track-count',
 'Native decoded audio duration differs from the declared presentation; a codec/priming-qualified conversion is required.':'media-aac-duration',
 'source decoder frame count':'media-fixture-frame-count',
 'source AAC exact samples':'media-fixture-aac-count',
 'Cancelled':'media-cancelled',
 'Invalid YUV plane geometry.':'media-yuv-source-geometry',
 'Flexible encoder input unavailable.':'media-encoder-flexible-input',
 'Invalid encoder plane geometry.':'media-encoder-plane-geometry',
 'Encoder destination already exists.':'media-encoder-destination-exists',
 'Device lacks a qualified H.264 encoder.':'media-avc-encoder-unavailable',
 'Encoder changed output format after start.':'media-encoder-format-change',
 'Encoded packet timing is not monotonic.':'media-encoded-packet-timing',
 'Encoder output unavailable.':'media-encoder-output-buffer',
 'Encoded packet cap reached.':'media-encoded-packet-cap',
 'Native encoder stalled.':'media-encoder-stalled',
 'Native encoder buffer too small.':'media-avc-input-buffer',
 'AAC input buffer too small.':'media-aac-input-buffer',
 'Encoder did not complete.':'media-encoder-eos',
 'Encoder emitted no media.':'media-encoder-no-output',
 'Approved original audio cannot be read.':'media-original-audio-unavailable',
 'Audio plan has empty output segment.':'media-audio-plan-empty',
 'Plan exceeds decoded audio.':'media-audio-plan-source-range',
 'Independent decoded output differs from selected source video planes.':'media-export-video-signature',
 'AAC sample length differs.':'media-export-aac-length',
 'AAC verification found a shifted or materially different audio window.':'media-export-aac-alignment',
 'Non-silent AAC priming/padding would change the selected timeline.':'media-export-aac-audible-padding',
 'Export destination already exists.':'media-mux-destination-exists',
 'Unexpected encoder tracks.':'media-mux-encoder-track-count',
 'Invalid encoded sample.':'media-mux-packet-size',
 'Truncated encoded sample.':'media-mux-packet-truncated',
 'Output exceeds file cap.':'media-mux-output-size-cap',
 'Native render plan is outside qualified bounds.':'media-render-plan-bounds',
 'Missing approved original.':'media-render-source-missing',
 'Non-exact native frame mapping.':'media-render-frame-map',
 'Too many repeated source decoding passes; shorten this native render.':'media-render-source-pass-cap',
 'Out-of-order selected output frame.':'media-render-frame-order',
 'Original frames changed or selected cut missing.':'media-render-source-cut-mismatch',
 'Render frame count mismatch.':'media-render-count',
 'Output must contain exactly one AVC and one AAC track.':'media-export-track-count',
 'Unexpected extra video frame.':'media-export-extra-video-frame',
 'Independent decoded export duration differs.':'media-export-clock',
 'Unqualified AAC edit metadata.':'media-aac-edit-metadata',
 'private fixture dir unavailable':'journal-private-entry',
 'source AAC exact reference byte count':'media-fixture-pcm-reference-size',
 'edited exact frame plan':'media-fixture-edit-plan-count',
 'native work directory unavailable':'native-fixture-workdir',
 'native decoded frames':'media-fixture-export-frame-count',
 'portable round-trip differs':'native-portable-roundtrip-differs',
 'actual Activity launch failed':'native-activity-launch',

 'Unqualified diagnostic fixture size.':'media-export-diagnostic-size',
 'AAC codec calibration is unqualified.':'media-aac-calibration',
 'AAC calibration destination already exists.':'media-aac-calibration-stage',
 'Unqualified own-output MP4 edit.':'media-export-edit-proof',
 'Audio plan length changed.':'media-export-audio-plan-length',
 'SHA-256 unavailable':'media-export-edit-hash',

 'AAC encoded packet count differs.':'media-export-packet-count',
 'Persisted AAC packet clock differs.':'media-aac-persisted-packet-clock',
 'Persisted AAC presentation clock differs.':'media-aac-persisted-presentation-clock',

}
def native_io_category(raw):
    matches=[]
    prefix='FAIL native qualification: java.io.IOException: '
    for line in raw.splitlines():
        line=re.sub(r'^INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*','',line.strip())
        if line.startswith(prefix):
            matches.append(NATIVE_IO_MESSAGES.get(line[len(prefix):]) if len(line)<=512 else None)
    return matches[0] if len(matches)==1 and matches[0] is not None else 'runtime-io'
FAILURE_CATEGORIES=frozenset(k for k,_ in FAILURE_RULES)|{"none","timeout","nonzero-exit","unknown-failure","unavailable"}|frozenset(NATIVE_IO_MESSAGES.values())
GATE_STEPS=("apk-preflight","guest-preflight","fresh-target","install-app","install-test",
            "runner-registration","capture-instrumentation","native-result","post-apk-sha","record-identity")


CONTEXT_PATTERNS={
 'frameworkFailedMarker':r'\bINSTRUMENTATION_FAILED\b',
 'frameworkAbortedMarker':r'\bINSTRUMENTATION_ABORTED\b',
 'frameworkStartStatus':r'^INSTRUMENTATION_STATUS:\s*id=ActivityManagerService\s*$',
 'frameworkErrorStatus':r'^INSTRUMENTATION_STATUS:\s*Error=',
 'nativeFailureMarker':r'^(?:INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*)?\s*FAIL native qualification\b',
 'processCrashReported':r'\bProcess crashed\b',
 'permissionDeniedPhrase':r'\bPermission denied\b',
 'permissionDenialPhrase':r'\bPermission Denial\b',
 'operationNotPermittedPhrase':r'\bOperation not permitted\b',
 'errnoEacces':r'\bEACCES\b', 'errnoEperm':r'\bEPERM\b',
 'securityException':r'\bSecurityException\b',
 'errnoException':r'\bErrnoException\b',
 'fileNotFoundException':r'\bFileNotFoundException\b',
}
PERMISSION_OPS=('open','openat','mkdir','mkdirat','rename','renameat','link','unlink','stat','lstat','read','write','fsync','chmod','access','mmap','mprotect','execve','dlopen')
AAC_CLOCK_BOUNDS={'declaredUs':(-1,130000000),'decodedSamples':(-1,6000000),'firstOffset':(-6000001,6000000),'delayPresent':(0,1),'delay':(-1,6000000),'paddingPresent':(0,1),'padding':(-1,6000000),'codedSamples':(-1,6000000),'presentationSamples':(-1,6000000),'editStart':(-1,6000000)}
def safe_aac_clock(v):
    if not isinstance(v,dict) or set(v)!=set(AAC_CLOCK_BOUNDS):return None
    if any(type(v[k]) is not int or not lo<=v[k]<=hi for k,(lo,hi) in AAC_CLOCK_BOUNDS.items()):return None
    if (v['delayPresent']==0 and v['delay']!=-1) or (v['paddingPresent']==0 and v['padding']!=-1):return None
    return {k:v[k] for k in AAC_CLOCK_BOUNDS}
def aac_clock(raw):
    if native_io_category(raw)!='media-aac-duration':return None
    rows=[]
    pattern='CUT_AAC_CLOCK_V1 '+' '.join(k+r'=(-?\d{1,9})' for k in AAC_CLOCK_BOUNDS)
    for line in raw.splitlines():
        line=re.sub(r'^INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*','',line.strip())
        if line.startswith('CUT_AAC_CLOCK_V1'):
            m=re.fullmatch(pattern,line)
            rows.append(safe_aac_clock(dict(zip(AAC_CLOCK_BOUNDS,map(int,m.groups())))) if m else None)
    return rows[0] if len(rows)==1 and rows[0] is not None else None


EXPORT_STAGES=('PROOF_REPROBE','ADMIT','OUTPUT_STAGE','PLAN','VIDEO_ENCODER_INIT','VIDEO_FRAMES','VIDEO_EOS','AUDIO_CALIBRATION','AUDIO_ENCODER_INIT','AUDIO_PCM','AUDIO_EOS','MUX','AAC_PRESENTATION_EDIT','OUTPUT_PROFILE','VIDEO_VERIFY','AUDIO_DECODE','AUDIO_CLOCK','PCM_VERIFY','OUTPUT_SYNC','REVISION_VERIFY','PORTABLE_PACK','PORTABLE_IMPORT','PORTABLE_VERIFY','ACTIVITY_LAUNCH')
def safe_export_stages(v):
    if not isinstance(v,list) or not 1<=len(v)<=len(EXPORT_STAGES):return None
    if any(type(x) is not str for x in v) or v!=list(EXPORT_STAGES[:len(v)]):return None
    return list(v)
def export_stage_context(raw):
    rows=[]
    for line in raw.splitlines():
        line=re.sub(r'^INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*','',line.strip())
        if line.startswith('CUT_EXPORT_STAGE_V1'):
            m=re.fullmatch(r'CUT_EXPORT_STAGE_V1 ([A-Z_]{1,32})',line)
            if not m or len(rows)>=len(EXPORT_STAGES):return None
            rows.append(m.group(1))
    return safe_export_stages(rows)


EXPORT_PCM_BOUNDS={'expected':(8192,600000),'decoded':(8192,600000),'signedLag':(-2048,2048),'zeroErrorPPM':(0,1000000000),'alignedErrorPPM':(0,1000000000),'candidateErrorPPM':(0,1000000000),'competitorErrorPPM':(0,1000000000)}
def safe_export_pcm(v):
    if not isinstance(v,dict) or set(v)!=set(EXPORT_PCM_BOUNDS):return None
    if any(type(v[k]) is not int or not lo<=v[k]<=hi for k,(lo,hi) in EXPORT_PCM_BOUNDS.items()):return None
    return {k:v[k] for k in EXPORT_PCM_BOUNDS}
def export_pcm(raw):
    if native_io_category(raw)!='media-export-aac-alignment':return None
    rows=[]
    pattern='CUT_EXPORT_PCM_V1 '+' '.join(k+r'=(-?\d{1,10})' for k in EXPORT_PCM_BOUNDS)
    for line in raw.splitlines():
        line=re.sub(r'^INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*','',line.strip())
        if line.startswith('CUT_EXPORT_PCM_V1'):
            m=re.fullmatch(pattern,line)
            rows.append(safe_export_pcm(dict(zip(EXPORT_PCM_BOUNDS,map(int,m.groups())))) if m else None)
    return rows[0] if len(rows)==1 and rows[0] is not None else None


EXPORT_FORMAT_BOUNDS={'codecClass':(0,2),'encDelay':(-1,8192),'encPadding':(-1,8192),'packets':(0,6000),'firstPts':(-1,130000000),'lastPts':(-1,130000000),'finalDuration':(-1,130000000),'finalDelay':(-1,8192),'finalPadding':(-1,8192)}
def safe_export_format(v):
    if not isinstance(v,dict) or set(v)!=set(EXPORT_FORMAT_BOUNDS):return None
    if any(type(v[k]) is not int or not lo<=v[k]<=hi for k,(lo,hi) in EXPORT_FORMAT_BOUNDS.items()):return None
    return {k:v[k] for k in EXPORT_FORMAT_BOUNDS}
def export_format(raw):
    if native_io_category(raw)!='media-export-aac-alignment':return None
    rows=[]
    pattern='CUT_EXPORT_FORMAT_V1 '+' '.join(k+r'=(-?\d{1,9})' for k in EXPORT_FORMAT_BOUNDS)
    for line in raw.splitlines():
        line=re.sub(r'^INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*','',line.strip())
        if line.startswith('CUT_EXPORT_FORMAT_V1'):
            m=re.fullmatch(pattern,line);rows.append(safe_export_format(dict(zip(EXPORT_FORMAT_BOUNDS,map(int,m.groups())))) if m else None)
    return rows[0] if len(rows)==1 and rows[0] is not None else None


OUTPUT_CLOCK_BOUNDS={'reason':(1,3),'coded':(1,6000000),'present':(1,6000000),'delay':(0,8192),'padding':(0,8192),'packets':(0,6000),'inputOrigin':(-8193,8192),'ptsUs':(-2000001,125000000),'emitted':(0,6000000),'bufferSamples':(-1,6000000),'normal':(0,1),'rawEnd':(-2,6000000),'shiftedEnd':(-2,6000000)}
def safe_output_clock(v):
    if not isinstance(v,dict) or set(v)!=set(OUTPUT_CLOCK_BOUNDS):return None
    if any(type(v[k]) is not int or not lo<=v[k]<=hi for k,(lo,hi) in OUTPUT_CLOCK_BOUNDS.items()):return None
    if v['coded']!=v['present']+v['delay']+v['padding'] or v['coded']%1024 or v['delay']%1024 or v['delay']+v['padding']>8192 or v['emitted']>v['present'] or v['packets']>v['coded']//1024:return None
    if any(v[k]>=0 and (v[k]%1024 or v[k]>v['coded']) for k in ('rawEnd','shiftedEnd')):return None
    return {k:v[k] for k in OUTPUT_CLOCK_BOUNDS}
def output_clock(raw):
    if native_io_category(raw) not in ('media-aac-pts-gap','media-aac-persisted-packet-clock','media-aac-persisted-presentation-clock'):return None
    rows=[]
    pattern='CUT_OUTPUT_AAC_CLOCK_V1 '+' '.join(k+r'=(-?\d{1,9})' for k in OUTPUT_CLOCK_BOUNDS)
    for line in raw.splitlines():
        line=re.sub(r'^INSTRUMENTATION_(?:STATUS|RESULT): stream=\s*','',line.strip())
        if line.startswith('CUT_OUTPUT_AAC_CLOCK_V1'):
            m=re.fullmatch(pattern,line);rows.append(safe_output_clock(dict(zip(OUTPUT_CLOCK_BOUNDS,map(int,m.groups())))) if m else None)
    return rows[0] if len(rows)==1 and rows[0] is not None else None

def failure_context(raw):
    facts={k:bool(re.search(p,raw,re.I|re.M)) for k,p in CONTEXT_PATTERNS.items()}
    op='unknown'
    denied=r'\b(?:Permission denied|Permission Denial|Operation not permitted|EACCES|EPERM)\b'
    for line in raw.splitlines():
        line=line[:1024]
        if not re.search(denied,line,re.I):continue
        m=re.search(r'\b('+'|'.join(PERMISSION_OPS)+r')(?:(?:\s+failed:)|(?:\s+[/\(])|(?:\s*:\s*)|(?:\()|(?:\s+\d+))',line,re.I)
        if m:op=m.group(1).lower();break
    return {**facts,'permissionOperation':op,'resultCodeCount':min(16,len(re.findall(r'^INSTRUMENTATION_CODE:\s*-?\d+\s*$',raw,re.M))),'aacClock':aac_clock(raw),'exportStages':export_stage_context(raw),'exportPcm':export_pcm(raw),'exportFormat':export_format(raw),'outputClock':output_clock(raw)}
def safe_failure_context(v):
    if not isinstance(v,dict) or any(type(v.get(k)) is not bool for k in CONTEXT_PATTERNS):return None
    if v.get('permissionOperation') not in ('unknown',*PERMISSION_OPS):return None
    count=v.get('resultCodeCount')
    if type(count) is not int or not 0<=count<=16:return None
    return {**{k:v[k] for k in CONTEXT_PATTERNS},'permissionOperation':v['permissionOperation'],'resultCodeCount':count,'aacClock':safe_aac_clock(v.get('aacClock')) if v['nativeFailureMarker'] else None,'exportStages':safe_export_stages(v.get('exportStages')),'exportPcm':safe_export_pcm(v.get('exportPcm')) if v['nativeFailureMarker'] else None,'exportFormat':safe_export_format(v.get('exportFormat')) if v['nativeFailureMarker'] else None,'outputClock':safe_output_clock(v.get('outputClock')) if v['nativeFailureMarker'] else None}

def failure_category(raw,exit_code,passed=False):
    if passed:return "none"
    if exit_code==124:return "timeout"
    for label,pattern in FAILURE_RULES:
        if re.search(pattern,raw,re.I):
            return native_io_category(raw) if label=="runtime-io" else label
    return "nonzero-exit" if exit_code else "unknown-failure"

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
    passed=exit_code==0 and codes==['-1'] and not failed and all(v=='passed' for v in results.values())
    return {'scope':'CUT actual disposable Android emulator instrumentation; not real device certification',
            'instrumentExit':exit_code,'resultCode':codes[-1] if len(codes)==1 else None,
            'checks':results,'explicitFailure':failed,'failureCategory':failure_category(raw,exit_code,passed),'failureContext':failure_context(raw),
            'passed':passed}
def main():
    p=argparse.ArgumentParser();p.add_argument('--log',type=Path,required=True);p.add_argument('--exit-code',type=int,required=True);p.add_argument('--out',type=Path,required=True);p.add_argument('--diagnose-only',action='store_true');a=p.parse_args()
    if not a.log.is_file() or a.log.is_symlink() or a.log.stat().st_size>4<<20:raise SystemExit('Missing or oversized instrumentation output')
    raw=a.log.read_text(encoding='utf-8',errors='replace')
    data={'failureCategory':failure_category(raw,a.exit_code),'failureContext':failure_context(raw)} if a.diagnose_only else summarize(raw,a.exit_code)
    with a.out.open('x',encoding='utf-8') as f:json.dump(data,f,sort_keys=True,indent=2);f.write('\n')
    print(json.dumps(data,sort_keys=True));return 0 if a.diagnose_only or data['passed'] else 1
if __name__=='__main__':sys.exit(main())
