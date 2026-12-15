#!/bin/sh
# Installs the image's own tmux and runs every package's tests as a normal user.
set -e
apt-get update -qq >/dev/null
apt-get install -y -qq tmux procps less >/dev/null 2>&1
useradd -m tester
echo "$(tmux -V)"
su tester -c '
  status=0
  for test in /tests/*.test; do
    name=$(basename "$test" .test | sed "s#__#/#g")
    cd "/src/$name"
    if "$test" -test.count=1 >/tmp/out.txt 2>&1; then
      echo "  ok    $name"
    else
      echo "  FAIL  $name"
      grep -B2 -A10 -- "--- FAIL" /tmp/out.txt || tail -20 /tmp/out.txt
      status=1
    fi
  done
  exit $status'
