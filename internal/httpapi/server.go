package httpapi

import (
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"
)

type Config struct {
	Home         Home
	Static       fs.FS // 웹 UI 정적 파일
	Password     string
	Tokens       Tokens
	Sessions     Sessions
	StoreReady   func() bool // 저장소에 한 번이라도 닿았는가. nil 이면 기다리지 않는다
	SecureCookie bool        // HTTPS 로만 접속할 때 켠다

	PublicURL  string            // 외부 도구가 인터넷에서 쓰는 주소. 비우면 토큰에 서명하지 않는다
	SigningKey *ecdsa.PrivateKey // P-256. PublicURL 이 있으면 꼭 있어야 한다
}

type server struct {
	home         Home
	static       fs.FS
	secureCookie bool
	mux          *http.ServeMux
	logins       *loginGate
	sessions     Sessions
	tokens       Tokens
	signer       *tokenSigner // 공개 주소가 없으면 nil
	ready        readiness

	loginFailures *repeatLog
	tokenFailures *repeatLog
	tokenLimited  *repeatLog
	reads         *repeatLog
	storeFailures *repeatLog
}

// New 는 docs/API.md 의 모든 경로와 정적 파일을 처리하는 핸들러를 만든다.
func New(cfg Config) (http.Handler, error) {
	if cfg.Password == "" {
		return nil, errors.New("httpapi: 웹 UI 비밀번호가 비어 있습니다")
	}
	var signer *tokenSigner
	if cfg.PublicURL != "" {
		host, err := parsePublicURL(cfg.PublicURL)
		if err != nil {
			return nil, err
		}
		if cfg.SigningKey == nil {
			return nil, errors.New("httpapi: 공개 주소가 있는데 서명 키가 없습니다")
		}
		signer = newTokenSigner(host, cfg.SigningKey)
	}
	s := &server{
		home:         cfg.Home,
		static:       cfg.Static,
		secureCookie: cfg.SecureCookie,
		mux:          http.NewServeMux(),
		logins:       newLoginGate(cfg.Password),
		sessions:     cfg.Sessions,
		tokens:       cfg.Tokens,
		signer:       signer,
		ready:        readiness{storeReady: cfg.StoreReady, started: time.Now()},

		loginFailures: newRepeatLog(slog.LevelWarn, "웹 로그인 실패", failureEvery),
		tokenFailures: newRepeatLog(slog.LevelWarn, "외부 도구 인증 실패", failureEvery),
		tokenLimited:  newRepeatLog(slog.LevelWarn, "외부 도구 요청 제한", failureEvery),
		reads:         newRepeatLog(slog.LevelInfo, "외부 도구 조회", readEvery),
		storeFailures: newRepeatLog(slog.LevelError, "저장소 연결 실패", failureEvery),
	}
	for _, rt := range s.routes() {
		s.mux.HandleFunc(rt.pattern, s.handle(rt))
	}
	s.mux.HandleFunc("/api/", s.unknownAPI)
	s.mux.HandleFunc("/", s.serveStatic)

	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, r, &apiError{http.StatusForbidden, "다른 사이트에서 보낸 요청은 받지 않습니다"})
	}))
	protected := csrf.Handler(s.mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer limitBodyRead(w) // 읽지 않은 본문은 net/http 가 응답 뒤에 마저 읽는다
		w.Header().Set("X-Content-Type-Options", "nosniff")
		protected.ServeHTTP(w, r)
	}), nil
}

type access int

const (
	webOnly access = iota // 빠뜨렸을 때 열리지 않도록 0 값은 로그인을 요구한다
	tokenOnly
	public
)

type route struct {
	pattern string
	access  access
	handler func(http.ResponseWriter, *http.Request) error
}

func (s *server) routes() []route {
	return []route{
		{"GET /healthz", public, s.healthz},
		{"GET /readyz", public, s.readyz},
		{"POST /api/login", public, s.login},

		{"POST /api/logout", webOnly, s.logout},
		{"GET /api/devices", webOnly, s.listDevices},
		{"GET /api/events", webOnly, s.events},
		{"POST /api/devices/{id}/command", webOnly, s.commandDevice},
		{"PATCH /api/devices/{id}", webOnly, s.renameDevice},
		{"DELETE /api/nodes/{node_id}", webOnly, s.removeNode},
		{"POST /api/commissions", webOnly, s.startCommission},
		{"GET /api/tokens", webOnly, s.listTokens},
		{"POST /api/tokens", webOnly, s.createToken},
		{"DELETE /api/tokens/{id}", webOnly, s.deleteToken},

		{"GET /api/integrations/devices", tokenOnly, s.logRead(s.integrationDevices)},
		{"POST /api/integrations/command", tokenOnly, s.integrationCommand},
		{"GET /api/integrations/state", tokenOnly, s.logRead(s.integrationState)},
	}
}

func (s *server) handle(rt route) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r, err := s.authorize(w, rt.access, r)
		if err == nil {
			err = rt.handler(w, r)
		}
		if err != nil {
			s.writeError(w, r, err)
		}
	}
}

// authorize 는 토큰으로 온 요청이면 어느 토큰인지 담은 요청을 돌려준다.
func (s *server) authorize(w http.ResponseWriter, a access, r *http.Request) (*http.Request, error) {
	switch a {
	case public:
		return r, nil
	case tokenOnly:
		raw := requestToken(r)
		if raw == "" {
			s.tokenFailures.add(r, "route", r.Pattern, "reason", "토큰 없음")
			return r, errBadToken
		}
		t, wait, ok, err := s.tokens.Use(r.Context(), raw)
		if err != nil {
			return r, err
		}
		if !ok {
			s.tokenFailures.add(r, "route", r.Pattern, "reason", "토큰 틀림")
			return r, errBadToken
		}
		r = withToken(r, t)
		if wait > 0 {
			s.tokenLimited.add(r, append(tokenAttrs(r), "route", r.Pattern)...)
			return r, tooManyRequests(w, wait, "요청이 너무 많습니다")
		}
		return r, nil
	default:
		return r, s.requireLogin(r)
	}
}

func (s *server) healthz(w http.ResponseWriter, _ *http.Request) error {
	return writeOK(w)
}

func (s *server) unknownAPI(w http.ResponseWriter, r *http.Request) {
	var allowed []string
	for _, method := range []string{"GET", "POST", "PATCH", "DELETE"} {
		probe := r.Clone(r.Context())
		probe.Method = method
		if _, pattern := s.mux.Handler(probe); pattern != "/api/" {
			allowed = append(allowed, method)
		}
	}
	if len(allowed) > 0 {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		s.writeError(w, r, errMethodNotAllowed)
		return
	}
	s.writeError(w, r, &apiError{http.StatusNotFound, "없는 API 경로입니다"})
}

func (s *server) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		s.writeError(w, r, errMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name != "" {
		// 폴더도 404 로 답해 FileServer 의 파일 목록을 막는다.
		if info, err := fs.Stat(s.static, name); err != nil || info.IsDir() {
			s.writeError(w, r, &apiError{http.StatusNotFound, "없는 페이지입니다"})
			return
		}
	}
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("Cache-Control", "no-cache")
	switch path.Ext(name) {
	case ".shortcut":
		h.Set("Content-Type", "application/octet-stream")
	case ".woff2":
		// embed 파일은 수정 시각이 없어 no-cache 면 열 때마다 통째로 다시 받는다. 글꼴은 파일 이름에 버전이 있다.
		h.Set("Content-Type", "font/woff2")
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.FileServerFS(s.static).ServeHTTP(w, r)
}

const (
	maxBody     = 64 << 10
	bodyTimeout = 10 * time.Second
)

// limitBodyRead 는 본문을 천천히 보내 연결을 붙잡지 못하게 한다. 서버 전체에 걸면 SSE 도 끊긴다.
func limitBodyRead(w http.ResponseWriter) {
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(bodyTimeout))
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	limitBodyRead(w)
	// 남겨 두면 처리하는 도중에 요청 ctx 가 취소된다.
	defer http.NewResponseController(w).SetReadDeadline(time.Time{})
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	err := dec.Decode(v)
	if err == nil {
		if _, err = dec.Token(); err == io.EOF {
			return nil
		}
	}
	if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
		return &apiError{http.StatusRequestEntityTooLarge, "요청이 너무 큽니다"}
	}
	return &apiError{http.StatusBadRequest, "요청 형식이 올바르지 않습니다"}
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if _, err := w.Write(b); err != nil {
		slog.Debug("응답을 보내지 못했습니다", "err", err)
	}
	return nil
}

func writeOK(w http.ResponseWriter) error {
	return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
