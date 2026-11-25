# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w -X github.com/syvoray/sfm/server/internal/buildinfo.Version=${VERSION} -X github.com/syvoray/sfm/server/internal/buildinfo.Commit=${COMMIT}" \
    -o /out/sfm ./cmd/sfm

FROM debian:trixie-slim
# ffmpeg and poppler-utils run as separate, bounded processes for the probe stage and thumbnails
# (prlimit, which bounds their memory, comes with util-linux in the base image).
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates ffmpeg poppler-utils \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 --no-create-home --shell /usr/sbin/nologin sfm \
    && mkdir -p /var/lib/sfm && chown 10001:10001 /var/lib/sfm
COPY --from=build /out/sfm /usr/local/bin/sfm
USER 10001
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=20s --retries=3 CMD ["/usr/local/bin/sfm", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/sfm"]
CMD ["serve"]
