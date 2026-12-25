package providersetup

import (
	"context"
	"io"
)

type NativeCommand struct {
	Binary string
	Args   []string
	Env    []string
	Input  string
	// Called serially. Returning true closes stdin after a protocol result.
	OnLine func(string, io.Writer) bool
}

type CommandRunner func(context.Context, NativeCommand) (int, error)
