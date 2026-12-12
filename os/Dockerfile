# Build environment for the Lute Airgap image: Buildroot's host dependencies,
# plus QEMU and OVMF for the boot test.
FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
        bc bison build-essential bzip2 ca-certificates cpio file flex git gzip \
        libelf-dev libncurses-dev libssl-dev patch perl python3 rsync sed tar \
        unzip wget xz-utils zstd \
        dosfstools e2fsprogs fdisk mtools ovmf python3-pexpect qemu-system-x86 \
    && rm -rf /var/lib/apt/lists/*

# Buildroot refuses some steps as root, and a build should not need it.
RUN useradd --create-home --uid 1000 builder \
    && mkdir -p /build /out && chown builder:builder /build /out
USER builder
WORKDIR /build
ENV LANG=C.UTF-8
