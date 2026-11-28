# Railway runs linux/amd64. The build embeds the pinned musl CLIs for that arch.
# The runtime image is the one static Go binary. It has no CLI source tree.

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
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/mcpager"]
