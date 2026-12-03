FROM golang:1.26.5-bookworm AS api-build
WORKDIR /src/apps/api
COPY apps/api/go.mod apps/api/go.sum ./
RUN go mod download
COPY apps/api/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/sysap-api ./cmd/api

FROM node:24.18.0-bookworm-slim AS web-build
WORKDIR /src
RUN corepack enable && corepack prepare pnpm@11.15.1 --activate
COPY . .
RUN pnpm install --frozen-lockfile --ignore-scripts
RUN pnpm --filter @sysap/web build

FROM node:24.18.0-bookworm-slim AS runtime
ENV NODE_ENV=production
WORKDIR /app
# The slim Node image has Node's bundled trust roots, but no system roots for
# the Go HTTPS client (Supabase Auth and JWKS). Keep certificate verification on.
COPY --from=api-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=web-build --chown=node:node /src/ /app/
COPY --from=api-build --chown=node:node /out/sysap-api /app/sysap-api
USER node
CMD ["node", "infra/render/start.mjs"]
