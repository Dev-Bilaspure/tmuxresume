#!/bin/sh
# Builds a workspace for recording the demo, kept apart from your own tmux
# server, sessions and shell history. See demo/README.md.
set -eu

d=${1:-$HOME/tmuxresume-demo}
repo=$(cd "$(dirname "$0")/.." && pwd)
tmux=$(command -v tmux)
sock=$d/tmux/tmux-$(id -u)/default

mkdir -p "$d/bin" "$d/zsh" "$d/state" "$d/tmux" "$d/shop/src"
(cd "$repo" && go build -o "$d/bin/tmuxresume" ./cmd/tmuxresume)

cat >"$d/shell" <<EOF
#!/bin/sh
unset TMUX TMUX_PANE
export TMUX_TMPDIR=$d/tmux TMUXRESUME_HOME=$d/state TMUXRESUME_CONFIG=$d/config.toml
export ZDOTDIR=$d/zsh PATH=$d/bin:\$PATH
cd $d/shop
exec zsh -l
EOF

cat >"$d/zsh/.zshrc" <<EOF
PROMPT='%F{blue}%1~%f %F{green}❯%f '
HISTFILE=$d/zsh/history
export PATH=$d/bin:\$PATH
EOF

printf '[restore]\nscrollback = 2000\n' >"$d/config.toml"

cat >"$d/bin/tmux" <<EOF
#!/bin/sh
if [ "\$*" = "new -s shop -n code" ]; then
	exec $tmux new -s shop -n code \\; source-file $d/layout.tmux
fi
exec $tmux "\$@"
EOF

cat >"$d/layout.tmux" <<EOF
split-window -h -l 47% -t shop:code.1 -c $d/shop
split-window -v -l 55% -t shop:code.2 -c $d/shop
new-window -d -n tests -c $d/shop
new-window -d -n db -c $d/shop
select-pane -t shop:code.1
run-shell -b '$d/type-when-ready shop:code.1 claude'
run-shell -b '$d/type-when-ready shop:code.2 "nvim src/cart.js"'
run-shell -b '$d/type-when-ready shop:code.3 "npm run dev"'
EOF

cat >"$d/type-when-ready" <<EOF
#!/bin/sh
for i in \$(seq 100); do
	[ "\$($tmux -S $sock display -p -t "\$1" '#{cursor_x}')" -gt 0 ] 2>/dev/null && break
	sleep 0.1
done
$tmux -S $sock send-keys -t "\$1" "\$2" Enter
EOF

cat >"$d/reset" <<EOF
#!/bin/sh
$tmux -S $sock kill-server 2>/dev/null
rm -rf $d/state/*
git -C $d/shop checkout -q .
clear
EOF

chmod +x "$d/shell" "$d/bin/tmux" "$d/type-when-ready" "$d/reset"

cat >"$d/shop/package.json" <<'EOF'
{
  "name": "shop",
  "version": "1.0.0",
  "type": "module",
  "scripts": {
    "dev": "node server.js"
  }
}
EOF

cat >"$d/shop/src/prices.js" <<'EOF'
export const prices = { tee: 25, mug: 12, cap: 18 }
EOF

cat >"$d/shop/src/cart.js" <<'EOF'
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
EOF

cat >"$d/shop/server.js" <<'EOF'
import http from 'node:http'
import { total } from './src/cart.js'

const green = s => `\x1b[32m${s}\x1b[0m`
const red = s => `\x1b[31m${s}\x1b[0m`
const dim = s => `\x1b[2m${s}\x1b[0m`

const server = http.createServer((req, res) => {
  const started = performance.now()
  let error
  if (req.url === '/checkout') {
    try {
      total({ items: [] })
    } catch (e) {
      error = e
    }
  }
  res.writeHead(error ? 500 : 200).end()
  const status = error ? red(500) : green(200)
  const ms = dim(`${Math.max(1, Math.round(performance.now() - started))}ms`)
  console.log(`${req.method.padEnd(5)} ${req.url.padEnd(14)} ${status} ${ms}`)
  if (error) {
    console.log(red(`  ${error.constructor.name}: ${error.message}`))
  }
})

server.listen(3000, async () => {
  console.log(`listening on ${green('http://localhost:3000')}\n`)
  for (const [method, path] of [['GET', '/'], ['GET', '/cart'], ['GET', '/cart.js'], ['POST', '/checkout']]) {
    await fetch(`http://localhost:3000${path}`, { method })
  }
})
EOF

if [ ! -d "$d/shop/.git" ]; then
	git -C "$d/shop" init -q
	git -C "$d/shop" add -A
	git -C "$d/shop" -c user.name=demo -c user.email=demo@example.com commit -qm "Shop"
fi
echo "Ready. Open a terminal that isn't inside tmux and run $d/shell"
