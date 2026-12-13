FROM ghcr.io/charmbracelet/vhs:v0.11.0
RUN apt-get update \
	&& apt-get install -y --no-install-recommends tmux zsh vim uuid-runtime fonts-inter \
	&& rm -rf /var/lib/apt/lists/*
ENTRYPOINT ["bash", "/vhs/inside.sh"]
