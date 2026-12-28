ARG VOICES_REVISION=e21c7de8d4eab79b902f0d61e662b3f21664b8d2

FROM alpine AS voices
ARG VOICES_REVISION
WORKDIR /voices
# This snapshot lists a missing model, two unsupported pinyin voices and a withdrawn recording.
RUN apk add --no-cache curl jq \
    && curl -fsSL "https://huggingface.co/rhasspy/piper-voices/resolve/${VOICES_REVISION}/voices.json" -o catalog.json \
    && jq -e 'del(.["no_NO-nvcc-medium", "zh_CN-chaowen-medium", "zh_CN-xiao_ya-medium", "pl_PL-bass-high"])' catalog.json > voices.json

FROM --platform=${BUILDOS}/${BUILDARCH} golang:alpine AS builder
WORKDIR /app
COPY go.* .
RUN go mod download
COPY *.go .
COPY static static

RUN GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOARM=${TARGETVARIANT} go build -trimpath -o gopipertts

FROM alpine AS piper
ARG TARGETARCH
ARG TARGETVARIANT
ARG BINARY_PIPER_VERSION='1.2.0'
RUN apk add --no-cache curl tar gzip \
    && mkdir /piper \
    && curl -L -s \
        "https://github.com/rhasspy/piper/releases/download/v${BINARY_PIPER_VERSION}/piper_${TARGETARCH}${TARGETVARIANT}.tar.gz" \
        | tar -zxvf - -C /piper


FROM debian:latest
ARG VOICES_REVISION
ARG TARGETARCH
ARG TARGETOS
ARG TARGETVARIANT
ENV VOICES_REVISION="${VOICES_REVISION}"
ENV VOICES_PATH="/voices"
ENV VOICES_JSON_PATH="/app/voices.json"
ENV PIPER_BINARY="/usr/share/piper/piper"
ENV PORT="8080"

HEALTHCHECK CMD curl http://localhost:${PORT}/api/healthcheck || exit 1

WORKDIR /app
VOLUME ["$VOICES_PATH"]

ENV GIN_MODE=release

RUN apt update && apt install -y --no-install-recommends \
    curl \
    ca-certificates \
    ffmpeg \
    && rm -rf /var/lib/apt/lists/*

COPY --from=piper /piper /usr/share
COPY --from=voices /voices/voices.json $VOICES_JSON_PATH
COPY --from=builder /app/gopipertts /app/gopipertts

CMD ["/app/gopipertts"]
