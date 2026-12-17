# Build from the repository root. NeoShowcase extracts /public; `docker run -p 8080:80` serves the same site locally.
FROM node:26.15.0-trixie-slim@sha256:d1bc497dd8ceb2b022365a924f667bca16d1cfe64079911ede70f426a8346818 AS build
WORKDIR /src/docs
COPY docs/package.json docs/package-lock.json ./
RUN npm ci
COPY prompts/ /src/prompts/
COPY assets/ /src/assets/
COPY config.example.yaml /src/
COPY docs/ ./
RUN npm run build

FROM joseluisq/static-web-server:2.44.3@sha256:ccf2d666ffe5f8ef2ec96bc40f07757605998c04b78f7d8fdb98a584dd4f5717
COPY --from=build /src/docs/.vitepress/dist /public
