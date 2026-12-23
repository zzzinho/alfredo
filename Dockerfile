# Alfredo 이미지. 설정은 환경 변수로 받고, 배포 값은 차트(deploy/alfredo)가 넘긴다.

# Go 가 교차 컴파일하므로 빌드 단계는 빌더의 플랫폼에서 돈다. 에뮬레이션이 필요 없다.
FROM --platform=$BUILDPLATFORM public.ecr.aws/docker/library/golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
RUN --mount=type=bind,target=. \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -trimpath -ldflags="-s -w" -o /out/alfredo ./cmd/alfredo

# 바이너리 하나만 둔다. 화면 파일은 바이너리에 들어 있고 셸·CA 인증서·사용자 목록은 쓰지 않는다.
FROM scratch
COPY --from=build /out/alfredo /alfredo
# matterjs-server 이미지의 사용자와 같다. UID 가 다르면 컨트롤러의 유닉스 소켓에 붙지 못한다.
USER 1000:1000
EXPOSE 8090
ENTRYPOINT ["/alfredo"]
