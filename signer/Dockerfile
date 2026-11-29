# Toolchain for building and testing the signer: Go, plus a C compiler and
# musl for the Falcon library, which is linked statically.
FROM golang:1.25-alpine
RUN apk add --no-cache build-base
ENTRYPOINT ["go"]
