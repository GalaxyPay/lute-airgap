# Chromium (through Playwright) and ffmpeg, for docs/demo: photographing
# Lute's screens (lute.mjs) and turning the animation into videos
# (export.mjs). The scripts are copied into /pw when they run, beside the
# playwright package they import.
FROM mcr.microsoft.com/playwright:v1.66.0-noble
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ffmpeg \
	&& rm -rf /var/lib/apt/lists/*
RUN mkdir /pw && cd /pw && npm init -y >/dev/null && npm i -s playwright@1.66.0
