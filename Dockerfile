# The build stage runs on the builder's platform and cross-compiles, so an arm64 image builds without emulating Go.
FROM --platform=$BUILDPLATFORM golang:1.26.10-trixie@sha256:fd9a91f0ece5664556f4851d06dce5e5b505a71166dffd385a03ba9d200b6983 AS build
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

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
# The image carries only what noctiluca needs. Users add the model CLI and other tools in an image built on this one.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates git \
    && rm -rf /var/lib/apt/lists/*
# The agent commits to the memory repository with its own git, which fails without an identity.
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
# The home directory holds the config, the data, and the model CLI's login, so users mount it from the host.
WORKDIR /home/noctiluca
ENV PATH=/home/noctiluca/.local/bin:$PATH
CMD ["noctiluca", "run"]
