//go:build linux || darwin || windows

// Package pirpc retains the Phase 0 experiments against the shared CLI transport.
package pirpc

import (
	"context"
	native "groupbot/internal/execution/pi"
)

type Spec = native.Spec
type Record = native.Record
type Client = native.Client

const MaxFrame = native.MaxFrame

func Open(ctx context.Context, spec Spec) (*Client, error) { return native.Open(ctx, spec) }
