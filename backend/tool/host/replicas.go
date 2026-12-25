package host

import (
	"context"
	"errors"
	"sync"
)

type ReplicaResult struct {
	Replica     int  `json:"replica"`
	Output      any  `json:"output,omitempty"`
	Unavailable bool `json:"unavailable,omitempty"`
}

// Replica numbers are one-based and stable for the configured order.
// Never let a model choose a destination outside this list.
func ReadReplicas(ctx context.Context, nodes []string, replica int, read func(context.Context, string) (any, error)) ([]ReplicaResult, error) {
	if len(nodes) == 0 || len(nodes) > 16 || replica < 0 || replica > len(nodes) {
		return nil, errors.New("invalid proxy replica")
	}
	offset := 0
	if replica > 0 {
		offset = replica - 1
		nodes = nodes[offset:replica]
	}
	results := make([]ReplicaResult, len(nodes))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, node := range nodes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result := ReplicaResult{Replica: offset + i + 1, Unavailable: true}
			select {
			case slots <- struct{}{}:
				out, err := read(ctx, node)
				<-slots
				if err == nil {
					result.Output = out
					result.Unavailable = false
				}
			case <-ctx.Done():
			}
			results[i] = result
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func CheckReplicas(ctx context.Context, nodes []string, test func(context.Context, string) error) error {
	results, err := ReadReplicas(ctx, nodes, 0, func(c context.Context, node string) (any, error) { return nil, test(c, node) })
	if err != nil {
		return err
	}
	for _, result := range results {
		if result.Unavailable {
			return errors.New("one or more web service replicas unavailable")
		}
	}
	return nil
}
