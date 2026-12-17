package main

import (
	"context"
	"errors"
	"time"
)

// Backend creates, lists and destroys one kind of job guest (a Linux LXC clone, a Windows linked-clone VM).
// The runner manager drives every backend through this interface and nothing else.
type Backend interface {
	// Create makes a guest from the golden template, delivers jitConfig to it, starts it and returns its id.
	// sizeLabel is a key of the config's `sizes` (small, large). On error nothing is left behind.
	Create(ctx context.Context, jitConfig, sizeLabel string) (id string, err error)
	// Reap stops and destroys the guest. A guest that is already gone is not an error.
	Reap(ctx context.Context, id string) error
	// List returns every guest this backend made and still has, in any state.
	List(ctx context.Context) ([]Instance, error)
}

type Instance struct {
	ID      string
	Name    string // the runner's name, when the backend can tell ("" when it can't)
	Created time.Time
}

var ErrNotImplemented = errors.New("backend not implemented")
