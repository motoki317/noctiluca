# Build from the repository root. NeoShowcase extracts /public; `docker run -p 8080:80` serves the same site locally.
FROM node:26.15.1-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS build
WORKDIR /src/docs
COPY docs/package.json docs/package-lock.json ./
RUN npm ci
COPY prompts/ /src/prompts/
COPY assets/ /src/assets/
COPY config.example.yaml /src/
COPY docs/ ./
RUN npm run build

FROM joseluisq/static-web-server:2.44.4@sha256:9816c7236b4ff2b591f0866870943efd56887803bf6fd4e7d7195790933b58d9
COPY --from=build /src/docs/.vitepress/dist /public
