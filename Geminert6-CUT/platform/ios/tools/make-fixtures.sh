#!/usr/bin/env bash
set -euo pipefail
: "${1:?Select a new fixture directory}"
test ! -e "$1"; mkdir -p "$1"
ffmpeg -hide_banner -loglevel error -nostdin -f lavfi -i 'testsrc2=size=1280x720:rate=30:duration=3.2' -an -t 3.2 -c:v libx264 -profile:v baseline -pix_fmt yuv420p -x264-params 'colorprim=bt709:transfer=bt709:colormatrix=bt709:fullrange=off' -movflags +write_colr -g 30 -bf 0 -crf 22 -threads 2 -colorspace bt709 -color_primaries bt709 -color_trc bt709 -color_range tv -video_track_timescale 90000 "$1/silent.mp4"
ffmpeg -hide_banner -loglevel error -nostdin -f lavfi -i 'testsrc2=size=1280x720:rate=30:duration=3.2' -f lavfi -i 'sine=frequency=997:sample_rate=48000:duration=3.2' -t 3.2 -c:v libx264 -profile:v baseline -pix_fmt yuv420p -x264-params 'colorprim=bt709:transfer=bt709:colormatrix=bt709:fullrange=off' -movflags +write_colr -g 30 -bf 0 -crf 22 -threads 2 -colorspace bt709 -color_primaries bt709 -color_trc bt709 -color_range tv -video_track_timescale 90000 -c:a aac -ar 48000 -ac 2 -b:a 160k "$1/tone.mp4"
