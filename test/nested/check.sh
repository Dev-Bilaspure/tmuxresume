#!/bin/sh
# Installs the image's own tmux and an SSH server, sets up a second user to
# stand in for another machine, and runs the cases as a normal user.
set -e
install() { apt-get install -y -qq tmux procps jq openssh-server openssh-client >/dev/null 2>&1; }
apt-get update -qq >/dev/null
# bullseye's security archive lists updates it no longer serves
install || { sed -i '/security/d' /etc/apt/sources.list && apt-get update -qq >/dev/null && install; }
cp /lab/.build/tmuxresume /lab/.build/claude /usr/local/bin/
useradd -m tester
useradd -m -s /bin/sh far

mkdir -p /run/sshd ~tester/.ssh ~far/.ssh ~far/.claude/projects/p
ssh-keygen -A >/dev/null
ssh-keygen -q -t ed25519 -N '' -f ~tester/.ssh/id_ed25519
cp ~tester/.ssh/id_ed25519.pub ~far/.ssh/authorized_keys
printf 'Host localhost\n  StrictHostKeyChecking no\n  UserKnownHostsFile /dev/null\n  LogLevel ERROR\n' >~tester/.ssh/config
touch ~far/.claude/projects/p/33333333-3333-4333-8333-333333333333.jsonl
for u in tester far; do
  echo "run-shell -b 'command -v tmuxresume >/dev/null && tmuxresume watch'" >/home/$u/.tmux.conf
  chown -R $u:$u /home/$u
done
chmod 700 ~tester/.ssh ~far/.ssh
/usr/sbin/sshd

su tester -c 'bash /lab/cases.sh'
