package awg

import "strings"

// ipcSecrets are the keys of a UAPI configuration that are secret. They were logged with the
// rest at debug, so the level could not be raised to look into a tunnel without leaking them.
var ipcSecrets = map[string]bool{
	"private_key":           true,
	"preshared_key":         true,
	"header_protection_key": true,
}

// maskIpc is a UAPI configuration for the log: its secrets are masked, and the rest, the public
// keys, the endpoints and the obfuscation parameters a mismatch with the server shows in, stays.
func maskIpc(ipc string) string {
	lines := strings.Split(ipc, "\n")
	for i, line := range lines {
		if key, value, found := strings.Cut(line, "="); found && value != "" && ipcSecrets[key] {
			lines[i] = key + "=***"
		}
	}
	return strings.Join(lines, "\n")
}
