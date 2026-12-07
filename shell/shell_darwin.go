//go:build darwin

package shell

import (
	"context"
	"fmt"
	"os/exec"
)

const darwinOpenBin = "/usr/bin/open"

// Test hook; replaced only in package tests.
var darwinRunCmd = runDarwinOpen

func platformReveal(ctx context.Context, clean string) error {
	// clean is guaranteed absolute (starts with "/"), so it cannot be parsed as a flag.
	return darwinRunCmd(ctx, "-R", clean)
}

func platformOpenFolder(ctx context.Context, clean string) error {
	return darwinRunCmd(ctx, clean)
}

func platformOpenFile(ctx context.Context, clean string) error {
	return darwinRunCmd(ctx, clean)
}

func platformOpenURL(ctx context.Context, rawURL string) error {
	return darwinRunCmd(ctx, rawURL)
}

func runDarwinOpen(ctx context.Context, args ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, darwinOpenBin, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(out) > 0 {
			return fmt.Errorf("%w: open: %w (%s)", ErrLaunchFailed, err, string(out))
		}
		return fmt.Errorf("%w: open: %w", ErrLaunchFailed, err)
	}
	return nil
}
