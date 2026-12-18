package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// cliSecretResolver resolves explicit standalone credential references without
// logging or persisting secret values.
type cliSecretResolver struct{}

func (cliSecretResolver) Resolve(ctx context.Context, ref string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", errors.New("credential resolution canceled")
	}
	scheme, target, ok := strings.Cut(strings.TrimSpace(ref), ":")
	if !ok || strings.TrimSpace(target) == "" {
		return "", errors.New("credential reference must use env:NAME or file:PATH")
	}
	switch scheme {
	case "env":
		value, exists := os.LookupEnv(target)
		if !exists || strings.TrimSpace(value) == "" {
			return "", errors.New("credential environment variable is not set or empty")
		}
		return value, nil
	case "file":
		info, err := os.Stat(target)
		if err != nil {
			return "", errors.New("credential file is unavailable")
		}
		if !info.Mode().IsRegular() {
			return "", errors.New("credential file must be a regular file")
		}
		if info.Mode().Perm()&0o077 != 0 {
			return "", errors.New("credential file permissions must not allow group/other access")
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return "", errors.New("credential file could not be read")
		}
		value := strings.TrimSpace(string(data))
		if value == "" {
			return "", errors.New("credential file is empty")
		}
		return value, nil
	default:
		return "", fmt.Errorf("unsupported credential reference scheme %q (use env: or file:)", scheme)
	}
}
