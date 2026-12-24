###
# Build the CSS
FROM node:24-trixie-slim AS css

WORKDIR /usr/src/

RUN corepack enable

COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile

COPY config ./config
COPY web ./web

RUN pnpm css

###
# Build the binary
FROM golang:1.27-trixie AS build

WORKDIR /usr/src/

RUN useradd -u 1001 nonroot && mkdir -p /out/logs /out/uploads /out/private-uploads /out/data && \
  chown nonroot /out/logs /out/uploads /out/private-uploads /out/data

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY ./cmd ./cmd
COPY ./config ./config
COPY ./internal ./internal
COPY ./web ./web

RUN go tool templ generate && \
  CGO_ENABLED=0 go build -v -trimpath -ldflags="-s -w" \
  -o /usr/local/bin/odinls \
  ./cmd/odinls

###
FROM scratch
WORKDIR /app

COPY --from=build /etc/passwd /etc/passwd
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /usr/local/bin/odinls ./bin/odinls
COPY --from=build /usr/src/web/public ./web/public
COPY --from=css /usr/src/web/public/styles ./web/public/styles
COPY --from=build --chown=nonroot /out/logs ./logs
# A new named volume mounted here copies this dir's ownership, so nonroot can
# write uploads and the database.
COPY --from=build --chown=nonroot /out/uploads ./uploads
COPY --from=build --chown=nonroot /out/private-uploads ./private-uploads
COPY --from=build --chown=nonroot /out/data ./data

USER nonroot

CMD ["./bin/odinls"]
