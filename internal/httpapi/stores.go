package httpapi

import (
	"context"
	"time"
)

// Token 은 외부 도구 하나에 준 연결 토큰이다. 원문은 만들 때 한 번만 보여 주고 저장하지 않는다.
type Token struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"` // 쓴 적이 없으면 null
}

// Tokens 와 Sessions 는 앱이 여러 개면 모두 같은 것을 본다. 물어볼 수 없으면 home.ErrStoreDown 을 감싼 오류를 돌려준다.

type Tokens interface {
	// Use 는 raw 인 토큰으로 요청 한 번을 쓴다. 그런 토큰이 없으면 ok 가 false 다.
	// wait 가 0보다 크면 토큰은 맞지만 요청 제한을 넘어 쓰지 않은 것이다.
	// 제한은 모든 앱을 합쳐 한꺼번에 RequestBurst 번, 그 뒤 RequestEvery 마다 한 번이다.
	Use(ctx context.Context, raw string) (t Token, wait time.Duration, ok bool, err error)
	// Exists 는 Delete 가 끝난 뒤에 부르면 어느 앱에서든 false 다.
	Exists(ctx context.Context, id string) (bool, error)
	// List 는 만든 순서다.
	List(ctx context.Context) ([]Token, error)
	Create(ctx context.Context, t Token, raw string) error
	// Delete 는 지운 토큰을 돌려준다. 없으면 ok 가 false 다.
	Delete(ctx context.Context, id string) (t Token, ok bool, err error)
}

// Sessions 는 웹 로그인이다. 비밀번호를 바꾸면 전에 만든 세션은 모두 끝난다.
type Sessions interface {
	// Create 는 SessionTTL 뒤에 끝나는 세션을 만든다. id 는 쿠키에 넣는 비밀이다.
	Create(ctx context.Context) (id string, err error)
	Alive(ctx context.Context, id string) (bool, error)
	// End 는 없는 세션이면 아무 일도 하지 않는다.
	End(ctx context.Context, id string) error
	// Changed 는 어떤 세션이 끝났을 때 닫히는 채널이다. 채널을 먼저 받고 나서 Alive 를 불러야 놓치지 않는다.
	// 알림은 빠질 수 있다. 오래 열린 연결은 가끔 Alive 를 다시 불러야 한다.
	Changed() <-chan struct{}
}
