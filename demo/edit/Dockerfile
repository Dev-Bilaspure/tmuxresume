FROM debian:bookworm-slim
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ffmpeg fonts-inter fontconfig librsvg2-bin \
	&& rm -rf /var/lib/apt/lists/*
