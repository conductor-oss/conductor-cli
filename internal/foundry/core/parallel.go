package core

import (
	"context"
	"sync"
)

type Result[T any] struct {
	Value T
	Err   error
}

// Parallel bounds concurrency and preserves input order, including failed results.
func Parallel[A, B any](ctx context.Context, inputs []A, limit int, run func(context.Context, A) (B, error)) []Result[B] {
	results := make([]Result[B], len(inputs))
	jobs := make(chan int)
	var group sync.WaitGroup
	for range min(max(limit, 1), len(inputs)) {
		group.Go(func() {
			for i := range jobs {
				results[i].Value, results[i].Err = run(ctx, inputs[i])
			}
		})
	}
	for i := range inputs {
		jobs <- i
	}
	close(jobs)
	group.Wait()
	return results
}
