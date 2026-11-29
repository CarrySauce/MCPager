# One static binary for linux/amd64. It embeds the pinned musl CLIs,
# including ortie. It does not install pass or GnuPG.
# cat and writefile are the Ortie storage argv programs. They are not tools.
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
	&& go build -trimpath -ldflags "-s -w" -o /out/mcpager ./cmd/mcpager \
	&& go build -trimpath -ldflags "-s -w" -o /out/cat ./cmd/cat \
	&& go build -trimpath -ldflags "-s -w" -o /out/writefile ./cmd/writefile

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/mcpager /mcpager
COPY --from=build /out/cat /bin/cat
COPY --from=build /out/writefile /bin/writefile
COPY config.docker.toml /etc/mcpager/config.toml
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/mcpager", "-config", "/etc/mcpager/config.toml"]
