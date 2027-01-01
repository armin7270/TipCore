package hcore

import (
	"encoding/json"
	"strings"
)

// redactSettingsJSON returns the settings JSON with secret values masked, for
// the debug log: the raw dump printed the LAN-sharing password (and any
// license key or app-proxy secret) in plain text into every shared log.
func redactSettingsJSON(raw string) string {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return "<unparsable settings>"
	}
	redactSecrets(value)
	out, err := json.Marshal(value)
	if err != nil {
		return "<unparsable settings>"
	}
	return string(out)
}

func redactSecrets(value any) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if isSecretKey(key) {
				if s, ok := item.(string); ok && s != "" {
					v[key] = "***"
					continue
				}
			}
			redactSecrets(item)
		}
	case []any:
		for _, item := range v {
			redactSecrets(item)
		}
	}
}

func isSecretKey(key string) bool {
	key = strings.ToLower(key)
	for _, part := range []string{"password", "secret", "license-key", "private-key", "token"} {
		if strings.Contains(key, part) {
			return true
		}
	}
	return false
}
