# One static binary for linux/amd64. It embeds the pinned musl CLIs,
# including ortie, and the static cat and writefile helpers.
# It does not install a shell, pass, or GnuPG.
# The image serves plain HTTP. It does not terminate TLS.

FROM golang:1.25-bookworm AS build

RUN apt-get update \
	&& apt-get install -y --no-install-recommends python3 ca-certificates \
	&& rm -rf /var/lib/apt/lists/*

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

ENV CGO_ENABLED=0 GOOS=linux GOARCH=amd64
RUN python3 scripts/fetch-clis.py \
	&& go build -trimpath -ldflags "-s -w" -o /out/mcpager ./cmd/mcpager

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/mcpager /mcpager
COPY config.docker.toml /etc/mcpager/config.toml
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/mcpager", "-config", "/etc/mcpager/config.toml"]
