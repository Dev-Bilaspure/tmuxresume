#!/bin/sh
# Installs the image's own tmux and runs the cases as a normal user.
set -e
apt-get update -qq >/dev/null
apt-get install -y -qq tmux procps >/dev/null 2>&1
cp /lab/.build/tmuxresume /lab/.build/claude /usr/local/bin/
useradd -m tester
su tester -c 'bash /lab/cases.sh'
