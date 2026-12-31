#!/usr/bin/env bash
# Original synthetic motion colors and an isolated verification tone. No
# music, third-party footage or protected material. Development-only encoder.
set -euo pipefail
: "${1:?Pass a new fixture output directory}"
test ! -e "$1"; mkdir "$1"
ffmpeg -hide_banner -loglevel error -nostdin -f lavfi -i 'testsrc2=size=1280x720:rate=30:duration=3.2' -an -t 3.2 -c:v libx264 -profile:v baseline -pix_fmt yuv420p -g 30 -bf 0 -crf 22 -threads 2 -colorspace bt709 -color_primaries bt709 -color_trc bt709 -color_range tv -x264-params colorprim=bt709:transfer=bt709:colormatrix=bt709:fullrange=off -movflags +write_colr -video_track_timescale 90000 "$1/silent.mp4"
ffmpeg -hide_banner -loglevel error -nostdin -f lavfi -i 'testsrc2=size=1280x720:rate=30:duration=3.2' -f lavfi -i 'sine=frequency=997:sample_rate=48000:duration=3.2' -t 3.2 -c:v libx264 -profile:v baseline -pix_fmt yuv420p -g 30 -bf 0 -crf 22 -threads 2 -colorspace bt709 -color_primaries bt709 -color_trc bt709 -color_range tv -x264-params colorprim=bt709:transfer=bt709:colormatrix=bt709:fullrange=off -movflags +write_colr -video_track_timescale 90000 -c:a aac -ar 48000 -ac 2 -b:a 160k "$1/tone.mp4"

# Independent reference presentation decoded only for synthetic QA, never runtime.
ffmpeg -hide_banner -loglevel error -nostdin -threads 2 -protocol_whitelist file,pipe -f mov -enable_drefs 0 -use_absolute_path 0 -i "$1/tone.mp4" -map 0:a:0 -vn -ac 2 -ar 48000 -f s16le -c:a pcm_s16le "$1/tone-reference.pcm"
test "$(wc -c < "$1/tone-reference.pcm")" -eq 614400
