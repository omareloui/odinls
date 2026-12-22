FROM golang:1.27-trixie

# For the bash commands to work properly
SHELL ["/bin/bash", "-o", "pipefail", "-c"]

WORKDIR /usr/src/

# templ is pinned as a Go tool in go.mod (run with `go tool templ`), so only air
# needs a global install.
RUN go install github.com/air-verse/air@v1.68.0

COPY go.mod go.sum ./

RUN go mod download && go build -o /dev/null github.com/a-h/templ/cmd/templ

COPY Makefile .
COPY .env .
COPY cmd cmd
COPY config config
COPY internal internal
COPY web web

RUN go tool templ generate

ENTRYPOINT [ "air" ]
CMD ["-c", "config/.air.toml"]
