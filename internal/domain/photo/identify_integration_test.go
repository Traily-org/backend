//go:build integration

package photo_test

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/photo"
)

// countingIdentifier counts its calls. It is slow on purpose, so concurrent
// confirmations overlap.
type countingIdentifier struct{ calls atomic.Int32 }

func (c *countingIdentifier) Identify(_ context.Context, file io.Reader, _ string) (photo.Identification, error) {
	c.calls.Add(1)
	_, _ = io.Copy(io.Discard, file)
	time.Sleep(50 * time.Millisecond)
	return photo.Identification{}, nil
}

func TestConfirmAndIdentify_ConcurrentConfirmations_IdentifyOnce(t *testing.T) {
	env, userID := newRetentionEnv(t)
	identifier := &countingIdentifier{}
	env.svc.SetIdentifier(identifier)
	p := env.upload(t, userID, true)

	const confirmations = 10
	// Open the connections first: otherwise the first confirmation is done
	// before the others get one, and they never overlap.
	conns := make([]*pgxpool.Conn, 0, confirmations)
	for range min(confirmations, int(env.pool.Config().MaxConns)) {
		conn, err := env.pool.Acquire(context.Background())
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		conns = append(conns, conn)
	}
	for _, conn := range conns {
		conn.Release()
	}

	var wg sync.WaitGroup
	var identified atomic.Int32
	start := make(chan struct{})
	for range confirmations {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start // all confirmations race from the same instant
			got, err := env.svc.ConfirmAndIdentify(context.Background(), userID, p.ID)
			if err != nil {
				t.Errorf("ConfirmAndIdentify() error = %v", err)
				return
			}
			if !got.Photo.Confirmed() {
				t.Errorf("photo not confirmed: %+v", got.Photo)
			}
			if got.Identification != nil {
				identified.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if n := identifier.calls.Load(); n != 1 {
		t.Errorf("identifier called %d times, want 1", n)
	}
	if n := identified.Load(); n != 1 {
		t.Errorf("%d answers carry an identification, want 1", n)
	}
}
