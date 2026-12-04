package aiclient

import (
	"context"
	"os/exec"
	"time"
)

func readClaudeKeychain(ctx context.Context) []byte {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	command := exec.Command("/usr/bin/security", "-q", "find-generic-password", "-s", "Claude Code-credentials", "-w")
	command.Env = cliBaseEnv()
	output := boundedCLIOutput{limit: 1 << 20}
	command.Stdout = &output
	if err := waitCLI(ctx, command); err != nil || output.exceeded || output.Len() == 0 {
		return nil
	}
	return output.Bytes()
}
