package main

import "context"

// windowsBackend is the P8-4 placeholder: Windows 11 linked clones of the Packer template with one warm spare,
// the JIT config delivered through the QEMU guest agent (or fw_cfg). Until P8-4 lands, no pool may use it: Create
// fails and List is empty, so a misconfigured pool shows up as create failures instead of silent success.
type windowsBackend struct{}

func (windowsBackend) Create(context.Context, string, string) (string, error) {
	return "", ErrNotImplemented
}
func (windowsBackend) Reap(context.Context, string, string) error { return ErrNotImplemented }
func (windowsBackend) List(context.Context) ([]Instance, error)   { return nil, nil }
