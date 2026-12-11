FROM node:22-bookworm
ARG OPENCODE_VERSION=latest
RUN apt-get update && apt-get install -y --no-install-recommends tmux python3 procps && rm -rf /var/lib/apt/lists/*
RUN npm install -g opencode-ai@${OPENCODE_VERSION}
ENV TERM=xterm-256color LANG=C.UTF-8 SHELL=/bin/bash
WORKDIR /root
