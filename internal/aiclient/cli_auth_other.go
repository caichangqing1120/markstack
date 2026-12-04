//go:build !darwin

package aiclient

import "context"

func readClaudeKeychain(context.Context) []byte { return nil }
