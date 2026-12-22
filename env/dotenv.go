package env

import (
	"bufio"
	"os"
	"strings"
)

// loadDotEnv sets the variables of a .env file that the process environment does not already have. An
// empty variable counts as missing unless keepEmpty is set.
func loadDotEnv(filepath string, keepEmpty bool) error {
	file, err := os.Open(filepath) //nolint:gosec // path is operator-supplied configuration
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			k := strings.TrimSpace(parts[0])
			v := strings.TrimSpace(parts[1])
			v = strings.Trim(v, `"'`)
			if cur, ok := os.LookupEnv(k); !ok || (cur == "" && !keepEmpty) {
				_ = os.Setenv(k, v)
			}
		}
	}
	return scanner.Err()
}
