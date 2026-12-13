#!/bin/sh
# Cuts /raw.mov into the demo GIFs, following the cut lists beside this script.
set -eu

work=$(mktemp -d)
band=84
semibold=$(fc-match -f '%{file}' 'Inter:semibold')

while IFS='|' read -r id text; do printf '%s' "$text" >"$work/caption-$id"; done </edit/captions.txt

# The pointer sat still during the recording; these paint it out.
mask() {
	arrow="delogo=x=1140:y=1180:w=34:h=44" beam="delogo=x=1132:y=1162:w=24:h=44"
	case $1 in
	A) echo "delogo=x=1950:y=1535:w=60:h=90," ;;
	I) echo "$beam," ;;
	BI) echo "$arrow,$beam," ;;
	esac
}

cut() {
	name=$1
	: >"$work/$name.list"
	n=0
	grep -v '^#' "/edit/$name.cuts" | while read -r start end speed caption pointer effect; do
		n=$((n + 1))
		length=$(awk "BEGIN { print ($end - $start) / $speed }")
		case $effect in
		out) fx=",fade=t=out:st=$(awk "BEGIN { print $length - 0.5 }"):d=0.5" ;;
		in) fx=",fade=t=in:st=0:d=0.4" ;;
		hold) fx=",tpad=stop_mode=clone:stop_duration=3" ;;
		*) fx="" ;;
		esac
		ffmpeg -nostdin -v error -y -ss "$start" -to "$end" -i /raw.mov -an \
			-vf "$(mask "$pointer")crop=2910:1776:0:72,scale=1280:-2:flags=lanczos,setpts=(PTS-STARTPTS)/$speed,fps=25,pad=iw:ih+$band:0:0:color=0x161b22,drawtext=fontfile=$semibold:textfile=$work/caption-$caption:fontsize=34:fontcolor=0xf0f6fc:x=(w-tw)/2:y=h-$band+($band-th)/2$fx" \
			-c:v libx264 -preset slow -crf 16 -pix_fmt yuv420p "$work/$name-$n.mp4"
		echo "file '$work/$name-$n.mp4'" >>"$work/$name.list"
	done
	ffmpeg -nostdin -v error -y -f concat -safe 0 -i "$work/$name.list" -c copy "$work/$name.mp4"
}

card() {
	rsvg-convert -w 132 -h 132 /logo.svg -o "$work/logo.png"
	printf '%s' "tmuxresume" >"$work/title"
	printf '%s' "Save and restore tmux sessions, AI conversations included" >"$work/tagline"
	printf '%s' "And more:  restore on start  ·  reopen closed panes  ·  snapshot history  ·  Codex & OpenCode" >"$work/more"
	printf '%s' "github.com/Dev-Bilaspure/tmuxresume" >"$work/url"
	size=$(ffprobe -v error -select_streams v -show_entries stream=width,height -of csv=s=x:p=0 "$work/main.mp4")
	ffmpeg -nostdin -v error -y -f lavfi -i "color=c=0x0d1117:s=$size:r=25:d=4" -i "$work/logo.png" -filter_complex \
		"[0][1]overlay=x=(W-w)/2:y=H/2-250,
		drawtext=fontfile=$(fc-match -f '%{file}' 'Inter:bold'):textfile=$work/title:fontsize=64:fontcolor=0xf0f6fc:x=(w-tw)/2:y=h/2-90,
		drawtext=fontfile=$semibold:textfile=$work/tagline:fontsize=32:fontcolor=0xc9d1d9:x=(w-tw)/2:y=h/2+5,
		drawtext=fontfile=$(fc-match -f '%{file}' 'Inter:medium'):textfile=$work/more:fontsize=24:fontcolor=0x3fb950:x=(w-tw)/2:y=h/2+85,
		drawtext=fontfile=$(fc-match -f '%{file}' 'Inter:medium'):textfile=$work/url:fontsize=22:fontcolor=0x8b949e:x=(w-tw)/2:y=h-70" \
		-c:v libx264 -preset slow -crf 16 -pix_fmt yuv420p "$work/card.mp4"
	length=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$work/main.mp4")
	ffmpeg -nostdin -v error -y -i "$work/main.mp4" -i "$work/card.mp4" -filter_complex \
		"[0][1]xfade=transition=fade:duration=0.6:offset=$(awk "BEGIN { print $length - 1.6 }"),format=yuv420p" \
		-c:v libx264 -preset slow -crf 16 /demo/demo.mp4
}

gif() {
	ffmpeg -nostdin -v error -y -i "$1" \
		-vf "fps=10,split[a][b];[a]palettegen=stats_mode=diff:max_colors=128[p];[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle" "$2"
}

cut main
cut reopen
card
gif /demo/demo.mp4 /demo/demo.gif
gif "$work/reopen.mp4" /demo/reopen.gif
