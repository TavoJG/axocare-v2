package acquire

import (
	"context"
	"errors"
	"sync/atomic"
)

// Bounded keeps at most one hardware call alive, including when a kernel read
// outlives its deadline. It never creates an unbounded pile of stuck goroutines.
type Bounded[T any] struct {
	busy atomic.Bool
	Read func(context.Context) T
}

func (b *Bounded[T]) Get(ctx context.Context) (T, error) {
	var zero T
	if !b.busy.CompareAndSwap(false, true) {
		return zero, errors.New("previous hardware call is still running")
	}
	ch := make(chan T, 1)
	go func() { defer b.busy.Store(false); ch <- b.Read(ctx) }()
	select {
	case v := <-ch:
		return v, nil
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}
