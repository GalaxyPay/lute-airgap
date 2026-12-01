# Toolchain for building and testing the signer: Go, plus a C compiler and
# musl for the Falcon library, which is linked statically.
#
# Pinned by digest, so a release is built with exactly this toolchain. To
# move to a newer Go: docker pull golang:<version>-alpine, then take the
# digest from docker inspect --format '{{index .RepoDigests 0}}'.
FROM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280
RUN apk add --no-cache build-base
ENTRYPOINT ["go"]
