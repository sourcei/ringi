# syntax=docker/dockerfile:1
FROM node:24-alpine AS build
RUN corepack enable
WORKDIR /app
COPY pnpm-workspace.yaml package.json pnpm-lock.yaml ./
COPY apps/web/package.json apps/web/
COPY packages/ui/package.json packages/ui/
COPY packages/api-client/package.json packages/api-client/
RUN --mount=type=cache,target=/root/.local/share/pnpm/store pnpm install --frozen-lockfile
COPY . .
RUN pnpm --filter @ringi/web build

# Caddy rebuilt from source so its Go dependencies can be patched ahead of
# the upstream image. Drop the --replace lines once a Caddy release ships
# these versions (check with: trivy image --ignore-unfixed ringi-web).
FROM caddy:2.11.9-builder-alpine AS caddy
RUN xcaddy build v2.11.9 \
	--replace golang.org/x/net=golang.org/x/net@v0.65.0 \
	--replace github.com/klauspost/compress=github.com/klauspost/compress@v1.20.2

FROM caddy:2.11.9-alpine
# Pick up Alpine security fixes released after the base image was built.
RUN apk upgrade --no-cache
COPY --from=caddy /usr/bin/caddy /usr/bin/caddy
COPY deploy/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /app/apps/web/dist /srv
EXPOSE 3000
