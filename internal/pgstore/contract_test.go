package pgstore_test

import (
	"testing"

	"github.com/zzzinho/alfredo/internal/pgstore"
	"github.com/zzzinho/alfredo/internal/storetest"
)

// opener 는 병렬로 도는 계약 시험이 서버의 연결 한도를 넘지 않게 한꺼번에 넷만 연다.
func opener[T any](pick func(*pgstore.Store) T) func(*testing.T) T {
	slots := make(chan struct{}, 4)
	return func(t *testing.T) T {
		slots <- struct{}{}
		t.Cleanup(func() { <-slots })
		dsn, _ := database(t)
		return pick(open(t, pgstore.Config{URL: dsn}))
	}
}

func TestTokens(t *testing.T) {
	storetest.TestTokens(t, opener((*pgstore.Store).Tokens))
}

func TestSessions(t *testing.T) {
	storetest.TestSessions(t, opener((*pgstore.Store).Sessions))
}

func TestRegistry(t *testing.T) {
	storetest.TestRegistry(t, opener((*pgstore.Store).Registry))
}
