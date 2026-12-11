FROM node:22-bookworm
ARG CLAUDE_VERSION=latest
RUN apt-get update && apt-get install -y --no-install-recommends tmux python3 procps && rm -rf /var/lib/apt/lists/*
RUN npm install -g @anthropic-ai/claude-code@${CLAUDE_VERSION}
ENV TERM=xterm-256color LANG=C.UTF-8 SHELL=/bin/bash
WORKDIR /root
