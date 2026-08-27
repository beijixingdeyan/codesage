# codesage — multi-stage build producing a scratch image < 20MB.
# Note: no "# syntax=docker/dockerfile:1" directive on purpose — the classic
# frontend is used so builds work without fetching the remote dockerfile
# frontend image (registry-restricted environments, mirrors, air-gaps).

FROM golang:1.27.0-alpine AS build

WORKDIR /src

# Cache module download layer (module is dependency-free, so this is a no-op today).
COPY go.mod go.sum* ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=none
# CGO_ENABLED=0 → fully static binary; -trimpath reproduces byte-identical builds.
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w \
      -X github.com/codesage/codesage/internal/version.Version=${VERSION} \
      -X github.com/codesage/codesage/internal/version.Commit=${COMMIT}" \
    -o /codesage ./cmd/codesage \
 && chmod +x /codesage

# ---- runtime image: scratch (no shell, no package manager, nothing to attack) ----
FROM scratch

# CA bundle so the binary can talk TLS if a future API client feature needs it.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt

COPY --from=build /codesage /codesage

VOLUME ["/data"]

EXPOSE 8787

ENTRYPOINT ["/codesage"]
CMD ["serve", "--addr", "0.0.0.0:8787", "--root", "/data"]