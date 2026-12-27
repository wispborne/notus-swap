//go:build !windows

package gpu

import "os"

// endWithUs does nothing here. If notus-swap is killed, nvidia-smi ends when
// it next prints, because nothing reads its output any more (SIGPIPE).
func endWithUs(*os.Process) {}
