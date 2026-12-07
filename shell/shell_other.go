//go:build !windows && !darwin && !linux

package shell

import "context"

func platformReveal(context.Context, string) error     { return ErrUnsupported }
func platformOpenFolder(context.Context, string) error { return ErrUnsupported }
func platformOpenFile(context.Context, string) error   { return ErrUnsupported }
func platformOpenURL(context.Context, string) error    { return ErrUnsupported }
