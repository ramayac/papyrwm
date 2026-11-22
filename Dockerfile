# syntax=docker/dockerfile:1

# ----------------------------------------------------------------------------
# Stage 1: Build binaries
# ----------------------------------------------------------------------------
FROM golang:1.27-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown

RUN CGO_ENABLED=0 go build \
    -ldflags "-X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildTime=${BUILD_TIME}" \
    -o /out/papyrwm ./cmd/papyrwm

RUN CGO_ENABLED=0 go build \
    -o /out/papyr-mock ./cmd/papyr-mock

# ----------------------------------------------------------------------------
# Stage 2: Test & lint environment
# ----------------------------------------------------------------------------
FROM build AS test

RUN apk add --no-cache xvfb xterm font-misc-misc xprop xrandr socat gcc musl-dev
RUN go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0

CMD ["sh", "-c", "go test -race -v -count=1 ./... && go test -race -v -count=1 -tags=integration ./... && golangci-lint run"]

# ----------------------------------------------------------------------------
# Stage 3: Plain VNC desktop
# ----------------------------------------------------------------------------
FROM alpine:3.20 AS vnc

RUN apk add --no-cache \
    xvfb \
    x11vnc \
    xterm \
    dmenu \
    font-misc-misc \
    xsetroot \
    xprop \
    xwininfo \
    xrandr

COPY --from=build /out/papyrwm /usr/local/bin/papyrwm
COPY --from=build /out/papyr-mock /usr/local/bin/papyr-mock
COPY papyrwm-ctl /usr/local/bin/papyrwm-ctl
COPY LICENSE THIRD_PARTY_NOTICES /usr/share/doc/papyrwm/
COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh
COPY docker/demo.sh /usr/local/bin/demo.sh
RUN chmod +x /usr/local/bin/*

RUN adduser -D -u 1000 papyr && \
    mkdir -p /home/papyr/.config/papyrwm

RUN printf '{\n  "terminals": ["xterm"],\n  "runners": ["dmenu_run"]\n}\n' > /home/papyr/.config/papyrwm/config.json && \
    printf 'papyr-mock -name red\npapyr-mock -name green\npapyr-mock -name blue\n' > /home/papyr/.config/papyrwm/autostart && \
    chown -R papyr:papyr /home/papyr

USER papyr
ENV HOME=/home/papyr

EXPOSE 5900
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]

# ----------------------------------------------------------------------------
# Stage 4: noVNC browser desktop (default)
# ----------------------------------------------------------------------------
FROM vnc AS novnc

USER root
RUN apk add --no-cache novnc websockify
USER papyr

EXPOSE 6080
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
