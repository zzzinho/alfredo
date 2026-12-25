package httpapi

// 테스트는 filestore 로 서버를 만든다. filestore 가 이 패키지를 쓰므로 테스트는 httpapi_test 에 둔다.

const (
	BodyTimeout  = bodyTimeout
	FailureEvery = failureEvery
	MaxLogText   = maxLogText
	ReadEvery    = readEvery
	TokenHeader  = tokenHeader
)

func RoutePatterns() []string {
	var patterns []string
	for _, rt := range (&server{}).routes() {
		patterns = append(patterns, rt.pattern)
	}
	return patterns
}
