FROM --platform=$BUILDPLATFORM alpine AS voices
WORKDIR /voices
COPY voices.revision .
# Native Piper lacks the Hebrew, Lithuanian, rules and Thai phonemizers.
RUN apk add --no-cache curl jq \
    && curl -fsSL "https://huggingface.co/rhasspy/piper-voices/resolve/$(cat voices.revision)/voices.json" -o catalog.json \
    && jq -e 'del(.["he_IL-saspeech-medium", "lt_LT-ingute-medium", "lt_LT-reginute1-medium", "st_ZA-google-medium", "tn_ZA-google-medium", "xh_ZA-google-medium", "th_TH-tsync2-medium"])' catalog.json > voices.json

FROM --platform=$BUILDPLATFORM golang:alpine AS builder
WORKDIR /app
COPY go.* .
RUN go mod download
COPY *.go voices.revision .
COPY static static
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
RUN export CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" GOARM="${TARGETVARIANT#v}" \
    && go build -trimpath -o gopipertts \
    && go test -c -trimpath -o verify \
    && go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' . > modules \
    && mkdir -p licenses/go \
    && cp "$(go env GOROOT)/LICENSE" "$(go env GOROOT)/PATENTS" licenses/go/ \
    && sort -u modules | while read -r path dir; do \
        mkdir -p "licenses/$path" \
        && cp "$dir"/LICENSE* "licenses/$path/" \
        && find "$dir" -maxdepth 1 -type f \( -name 'NOTICE*' -o -name 'PATENTS*' -o -name 'THIRD-PARTY*' \) \
            -exec cp {} "licenses/$path/" \; || exit 1; \
    done

FROM debian:forky-slim@sha256:bb5ddb306e3f22778718ecf5a431d5238d01301ff307429a3f0ca9f3fbd0015c AS base

FROM base AS piper
WORKDIR /src
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential ca-certificates cmake curl git libonnxruntime-dev libsonic-dev
ARG PIPER_REVISION=d38c23a6bfcd8f35341a01f44136883a622402bd
RUN curl -fsSL "https://codeload.github.com/OHF-Voice/piper1-gpl/tar.gz/$PIPER_REVISION" -o piper.tar.gz \
    && echo "e607ccdc4f5eff11b7c85ba45f229c6fe1d4ee53aecf66cc9c7c4ae694362261  piper.tar.gz" | sha256sum -c - \
    && tar -xzf piper.tar.gz --strip-components=1 \
    && cmake -S libpiper -B build -DCMAKE_BUILD_TYPE=Release \
        -DCMAKE_INSTALL_PREFIX=/opt/piper -DCMAKE_INSTALL_RPATH='$ORIGIN/../lib' \
    && cmake --build build --parallel 2 \
    && cmake --install build --strip \
    && ln -s ../share/espeak-ng-data /opt/piper/bin/espeak-ng-data
ARG G2PW_REVISION=b9328ce8129c4717a70f16a2688542a0197541dd
RUN mkdir /opt/piper/g2pw && for file in char_bopomofo_dict.json \
        bopomofo_to_pinyin_wo_tune_dict.json bert-base-chinese_s2t_dict.txt; do \
        curl -fsSL "https://raw.githubusercontent.com/GitYCC/g2pW/$G2PW_REVISION/g2pw/$file" \
            -o "/opt/piper/g2pw/$file" || exit 1; \
    done
COPY Dockerfile README.md .
RUN mkdir licenses/espeak-ng licenses/open-jtalk licenses/mecab licenses/nlohmann-json \
    && cp build/espeak_ng/src/espeak_ng_external/COPYING* licenses/espeak-ng/ \
    && cp build/open_jtalk/src/openjtalk_external/src/COPYING licenses/open-jtalk/ \
    && cp build/open_jtalk/src/openjtalk_external/src/mecab/COPYING licenses/mecab/ \
    && curl -fsSL https://raw.githubusercontent.com/nlohmann/json/v3.11.2/LICENSE.MIT \
        -o licenses/nlohmann-json/LICENSE.MIT \
    && echo "86b998c792894ccb911a1cb7994f7a9652894e7a094c0b5e45be2f553f45cf14  licenses/nlohmann-json/LICENSE.MIT" | sha256sum -c - \
    && cp -r COPYING licenses /opt/piper/ \
    && tar --exclude-vcs --exclude=mecab-naist-jdic -czf /opt/piper/source.tar.gz \
        COPYING licenses Dockerfile README.md setup.py libpiper build/espeak_ng/src/espeak_ng_external \
        build/open_jtalk/src/openjtalk_external

FROM base AS runtime
ENV VOICES_PATH="/voices"
ENV VOICES_JSON_PATH="/app/voices.json"
ENV PORT="8080"
ENV GIN_MODE=release
WORKDIR /app
RUN apt-get update && apt-get install -y --no-install-recommends \
    curl ca-certificates ffmpeg libonnxruntime1.32 open-jtalk-mecab-naist-jdic \
    && rm -rf /var/lib/apt/lists/*

COPY --from=piper /opt/piper/ /usr/share/piper/
RUN ln -s /var/lib/mecab/dic/open-jtalk/naist-jdic /usr/share/piper/openjtalk \
    && /usr/share/piper/bin/piper_exe --version
COPY --from=voices /voices/voices.json /app/voices.json
COPY --from=builder /app/gopipertts /app/gopipertts
COPY --from=builder /app/licenses /app/licenses
COPY LICENSE .

FROM runtime AS verification
COPY --from=builder /app/verify /app/verify
ENV PIPER_TEST=all
CMD ["/app/verify", "-test.v", "-test.run=^TestPiperSynthesis$", "-test.timeout=2h"]

FROM runtime
ARG VERIFY_PIPER=0
RUN --mount=type=bind,from=builder,source=/app/verify,target=/app/verify \
    --mount=type=cache,target=/voices \
    if test "$VERIFY_PIPER" = 1; then \
        PIPER_TEST=smoke /app/verify -test.run='^TestPiperSynthesis$'; \
    fi
VOLUME ["/voices"]
HEALTHCHECK CMD curl -f http://localhost:${PORT}/api/healthcheck || exit 1
CMD ["/app/gopipertts"]
