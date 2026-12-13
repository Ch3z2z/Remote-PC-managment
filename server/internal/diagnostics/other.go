//go:build !linux && !windows

package diagnostics

import (
	"context"
	"errors"
)

var err = errors.New("unsupported OS: use Linux or Windows")

func cpu() (uint64, uint64, error)                        { return 0, 0, err }
func memory() (uint64, uint64, error)                     { return 0, 0, err }
func disk() (uint64, uint64, error)                       { return 0, 0, err }
func inventory(context.Context) ([]string, string, error) { return nil, "", err }
