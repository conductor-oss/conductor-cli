package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/render"
)

// Each blocking read owns its buffer, so cancellation cannot race with reuse.
// A caller-owned reader can remain blocked; main exits without waiting for it.
type cancelReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r cancelReader) Read(p []byte) (int, error) {
	type result struct {
		data []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() { buffer := make([]byte, len(p)); n, err := r.reader.Read(buffer); ch <- result{buffer[:n], err} }()
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	case v := <-ch:
		return copy(p, v.data), v.err
	}
}
func readLines(ctx context.Context, in io.Reader) ([]string, error) {
	result := []string{}
	scanner := bufio.NewScanner(cancelReader{ctx, in})
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			result = append(result, line)
		}
	}
	return result, scanner.Err()
}
func readValues(ctx context.Context, in io.Reader, values []string) ([]string, error) {
	result := []string{}
	for _, value := range values {
		if value != "-" {
			result = append(result, value)
			continue
		}
		lines, err := readLines(ctx, in)
		if err != nil {
			return nil, err
		}
		result = append(result, lines...)
	}
	return result, nil
}
func (a *app) requireInteractive(identifier string) error {
	if identifier == "-" || !a.streams.InTTY || !a.streams.ErrTTY {
		return fault.New(2, "refusing to delete without --yes when not interactive")
	}
	return nil
}

// confirmDelete returns a nil result when the user declines.
func (a *app) confirmDelete(ctx context.Context, r request) (any, error) {
	id, err := a.service.Resolve(ctx, r.selector())
	if err != nil {
		return nil, err
	}
	a.progress.pause()
	if _, err = fmt.Fprintf(a.streams.Err, "Delete sandbox %s (%s)? [y/N] ", render.Safe(r.selector().String(), true), id); err != nil {
		return nil, err
	}
	scanner := bufio.NewScanner(cancelReader{ctx, a.streams.In})
	if !scanner.Scan() {
		return nil, scanner.Err()
	}
	answer := strings.ToLower(strings.TrimSpace(scanner.Text()))
	if answer != "y" && answer != "yes" {
		return nil, nil
	}
	return a.service.DeleteResolved(ctx, r.selector().String(), id, r.policy())
}
func (a *app) batch(ctx context.Context, spec commandSpec, r request) error {
	ids, err := readLines(ctx, a.streams.In)
	if err != nil {
		return err
	}
	refs := make([]core.Selector, len(ids))
	for i, value := range ids {
		if r.name == "-" {
			refs[i].Name = value
		} else {
			refs[i].ID = value
		}
	}
	s, err := a.service.ForBatch(ctx, refs)
	if err != nil {
		return err
	}
	results := core.Parallel(ctx, refs, 4, func(ctx context.Context, ref core.Selector) (any, error) {
		item := r
		item.name, item.identifier = ref.Name, ref.ID
		return spec.run(ctx, s, item)
	})
	completed := true
	for _, result := range results {
		if result.Err != nil {
			completed = false
			break
		}
	}
	a.progress.stopUpdates(completed)
	values := []any{}
	var failures []error
	for _, result := range results {
		if result.Err != nil {
			a.code = fault.From(result.Err).Exit
			failures = append(failures, result.Err)
			continue
		}
		values = append(values, result.Value)
	}
	if err := render.Errors(a.streams.Err, failures, a.mode); err != nil {
		return err
	}
	if len(values) == 0 {
		return render.Result(a.streams.Out, emptyBatch(spec.name), a.mode)
	}
	return render.Result(a.streams.Out, values, a.mode)
}

func emptyBatch(command string) any {
	switch command {
	case "get":
		return []core.Detail{}
	case "status":
		return []core.Status{}
	default:
		return []core.Accepted{}
	}
}
