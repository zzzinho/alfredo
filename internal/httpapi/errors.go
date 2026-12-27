package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

// apiError 는 이 패키지가 만드는 오류다. message 는 그대로 사용자에게 보인다.
type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }

var (
	errNotLoggedIn      = &apiError{http.StatusUnauthorized, "로그인이 필요합니다"}
	errBadToken         = &apiError{http.StatusUnauthorized, "토큰이 올바르지 않습니다. 웹 UI에서 새 토큰을 만들어 주세요"}
	errMethodNotAllowed = &apiError{http.StatusMethodNotAllowed, "이 경로에서 받지 않는 메서드입니다"}
)

func tooManyRequests(w http.ResponseWriter, wait time.Duration, reason string) error {
	seconds := strconv.Itoa(int((wait + time.Second - 1) / time.Second))
	w.Header().Set("Retry-After", seconds)
	return &apiError{http.StatusTooManyRequests, reason + ". " + seconds + "초 뒤 다시 시도해 주세요"}
}

var homeErrors = []struct {
	target error
	status int
}{
	{home.ErrNotFound, http.StatusNotFound},
	{home.ErrNameTaken, http.StatusConflict},
	{home.ErrUnsupported, http.StatusUnprocessableEntity},
	{home.ErrRejected, http.StatusBadGateway},
	{home.ErrOffline, http.StatusServiceUnavailable},
	{home.ErrControllerDown, http.StatusServiceUnavailable},
	{home.ErrStoreDown, http.StatusServiceUnavailable},
	{home.ErrTimeout, http.StatusGatewayTimeout},
}

func describeError(err error) (status int, message string) {
	if e, ok := errors.AsType[*apiError](err); ok {
		return e.status, e.message
	}
	if errors.Is(err, home.ErrInvalid) {
		return http.StatusBadRequest, err.Error()
	}
	for _, e := range homeErrors {
		if errors.Is(err, e.target) {
			return e.status, e.target.Error()
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return http.StatusGatewayTimeout, home.ErrTimeout.Error()
	}
	return http.StatusInternalServerError, "서버에서 문제가 생겼습니다. 잠시 뒤 다시 시도해 주세요"
}

func (s *server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	status, message := describeError(err)
	if status >= 500 {
		s.logFailure(r, status, err)
	}
	if strings.HasPrefix(r.URL.Path, "/api/integrations/") {
		writeSentence(w, r, status, message)
		return
	}
	writeJSON(w, status, result{Message: message})
}

// logFailure 는 저장소가 멈춘 동안의 실패를 묶는다. 이때는 모든 요청이 같은 이유로 실패한다.
func (s *server) logFailure(r *http.Request, status int, err error) {
	switch {
	case r.Context().Err() != nil: // 요청한 쪽이 떠났다
	case errors.Is(err, home.ErrStoreDown):
		s.storeFailures.addDetail(append([]any{"err", err}, from(r)...), "route", r.Pattern)
	default:
		slog.Error("요청 실패", "method", r.Method, "path", r.URL.Path, "status", status, "err", err)
	}
}

// result 는 오류와 외부 도구 응답의 모양이다.
type result struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// redactedError 는 오류 원문에 섞인 비밀 값을 가린다.
type redactedError struct {
	err    error
	secret string
}

func (e *redactedError) Error() string {
	return strings.ReplaceAll(e.err.Error(), e.secret, "***")
}

func (e *redactedError) Unwrap() error { return e.err }
