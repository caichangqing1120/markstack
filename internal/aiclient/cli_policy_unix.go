//go:build !windows

package aiclient

func claudeRegistryPolicyPresent() bool { return false }
