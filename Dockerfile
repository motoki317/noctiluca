# Cross-compile on the builder's platform to avoid emulating Go for arm64.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG REVISION=unknown
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X main.version=$VERSION -X main.revision=$REVISION" \
      -o /out/noctiluca ./cmd/noctiluca

FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979
# The model CLI installers need curl to download into the mounted home directory.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl git tini \
    && rm -rf /var/lib/apt/lists/*
# git commit fails without a user identity.
RUN git config --system user.name noctiluca \
    && git config --system user.email noctiluca@localhost \
    && groupadd --gid 1000 noctiluca \
    && useradd --uid 1000 --gid noctiluca --create-home noctiluca
COPY --from=build /out/noctiluca /usr/local/bin/noctiluca
COPY LICENSE /usr/share/doc/noctiluca/LICENSE
ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.source=https://github.com/motoki317/noctiluca \
      org.opencontainers.image.licenses=MIT \
      org.opencontainers.image.version=$VERSION \
      org.opencontainers.image.revision=$REVISION
USER noctiluca
WORKDIR /home/noctiluca
# The directories that the model CLI installers use.
ENV PATH=/home/noctiluca/.local/bin:/home/noctiluca/.opencode/bin:$PATH
ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["noctiluca", "run"]
