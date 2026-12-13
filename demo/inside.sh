#!/usr/bin/env bash
set -euo pipefail

export HOME=/demo ZDOTDIR=/demo SHELL=/bin/zsh LANG=C.UTF-8 TERM=xterm-256color
export PATH=/demo/bin:$PATH CLAUDE_CONFIG_DIR=/demo/.claude
unset TMUX TMUX_PANE

shop=/demo/projects/shop
mkdir -p /demo/bin "$shop/src" /demo/.config/tmuxresume
cp /vhs/.build/tmuxresume /vhs/claude /vhs/npm /demo/bin/

cat >/demo/.zshrc <<'ZSH'
PROMPT='%F{blue}%1~%f %F{green}❯%f '
ZSH

cat >/demo/.vimrc <<'VIM'
syntax on
set number noswapfile shortmess+=I laststatus=0 noshowmode noruler
colorscheme habamax
VIM

cat >/demo/.tmux.conf <<'TMUX'
set -g base-index 1
set -g pane-base-index 1
set -g escape-time 0
set -g default-terminal tmux-256color
set -g status-style bg=#3fb950,fg=#0d1117
set -g status-left '#[bold] #S  '
set -g status-right ''
set -g window-status-format ' #I:#W '
set -g window-status-current-format '#[bg=#0d1117,fg=#3fb950,bold] #I:#W '
set -g message-style bg=#0d1117,fg=#f0f6fc
set -g pane-border-style fg=#30363d
set -g pane-active-border-style fg=#3fb950
run-shell -b 'command -v tmuxresume >/dev/null && tmuxresume watch'
TMUX

cat >/demo/layout.tmux <<TMUX
send-keys -t shop:code.1 'claude' Enter
split-window -h -l 47% -t shop:code.1 -c $shop
send-keys -t shop:code.2 'vim src/cart.js' Enter
split-window -v -l 55% -t shop:code.2 -c $shop
send-keys -t shop:code.3 'npm run dev' Enter
new-window -d -n tests -c $shop
new-window -d -n db -c $shop
select-pane -t shop:code.1
TMUX

cat >/demo/.config/tmuxresume/config.toml <<'TOML'
[restore]
scrollback = 2000
TOML

cat >"$shop/src/cart.js" <<'JS'
import { prices } from './prices.js'

export function total(cart) {
  const currency = cart.items[0].currency
  const sum = cart.items.reduce(
    (s, item) => s + item.price, 0)
  return { sum, currency }
}

export function addItem(cart, id) {
  cart.items.push({ id, price: prices[id] })
}
JS

scenes=(1-session 2-crash 3-resume 4-continue)
captions=(
	"Your tmux session: Claude, your editor, a dev server"
	"Then tmux dies: a reboot, a crash, a kill-server"
	"Afterwards, one command"
	"Everything is back, and Claude carries on"
)

cd /vhs
font=$(fc-match -f '%{file}' 'Inter:semibold')
band=84
: >.build/list.txt
for i in "${!scenes[@]}"; do
	scene=${scenes[i]}
	vhs "scenes/$scene.tape"
	printf '%s' "${captions[i]}" >".build/$scene.txt"
	length=$(ffprobe -v error -show_entries format=duration -of csv=p=0 ".build/$scene.mp4")
	extra=""
	case $scene in
	2-crash) extra=",fade=t=out:st=$(awk "BEGIN { print $length - 0.5 }"):d=0.5" ;;
	3-resume) extra=",fade=t=in:st=0:d=0.4" ;;
	4-continue) extra=",tpad=stop_mode=clone:stop_duration=2.5" ;;
	esac
	ffmpeg -v error -y -i ".build/$scene.mp4" -vf "fps=25,pad=iw:ih+$band:0:$band:color=0x161b22,drawtext=fontfile=$font:textfile=.build/$scene.txt:fontsize=32:fontcolor=0xf0f6fc:x=(w-tw)/2:y=($band-th)/2+10$extra" \
		-c:v libx264 -pix_fmt yuv420p ".build/caption-$scene.mp4"
	echo "file 'caption-$scene.mp4'" >>.build/list.txt
done

ffmpeg -v error -y -f concat -safe 0 -i .build/list.txt -c copy demo.mp4
ffmpeg -v error -y -i demo.mp4 \
	-vf "fps=12,split[a][b];[a]palettegen=stats_mode=diff:max_colors=128[p];[b][p]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle" \
	demo.gif
