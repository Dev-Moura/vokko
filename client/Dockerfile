# Client Dockerfile — Vokko Rust/GTK4 client
# Uses pre-built binary from host build context.
# Host: Ubuntu 26.04.1 LTS — binary linked against Ubuntu GLIBC.
FROM ubuntu:26.04

# Install GTK4 and runtime dependencies required by the binary
RUN apt-get update && apt-get install -y --no-install-recommends \
    libgtk-4-1 \
    libasound2 \
    liblzma6 \
    libpangocairo-1.0-0 \
    libpango-1.0-0 \
    libharfbuzz0b \
    libfribidi0 \
    libfontconfig1 \
    libjpeg-turbo0 \
    libwebp7 \
    libpng16-16 \
    libtiff5 \
    libcurl4 \
    libgcc-s1 \
    libstdc++6 \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

# Copy the pre-built binary from the host build context
# This binary was compiled on Ubuntu 26.04 with: cargo build --features "gui voice audio" --bin vokko-client
COPY vokko-client .

CMD ["./vokko-client"]