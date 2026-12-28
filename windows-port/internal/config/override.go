package config

import (
	"fmt"
	"strings"
)

// ApplyOverride applies a single "key=value" (or "key value") override to an
// already parsed configuration, as used by the --override CLI flag.
func ApplyOverride(cfg *Config, kv string) error {
	if cfg == nil {
		return fmt.Errorf("nil config")
	}
	sep := strings.IndexByte(kv, '=')
	if sep < 0 {
		// allow "key value" form
		if i := strings.IndexAny(kv, " \t"); i > 0 {
			sep = -1
			key := strings.TrimSpace(kv[:i])
			val := strings.TrimSpace(kv[i+1:])
			return applyKV(cfg, key, val)
		}
		return fmt.Errorf("invalid override %q: expected key=value", kv)
	}
	key := strings.TrimSpace(kv[:sep])
	val := strings.TrimSpace(kv[sep+1:])
	return applyKV(cfg, key, val)
}

func applyKV(cfg *Config, key, val string) error {
	if key == "" {
		return fmt.Errorf("empty option name")
	}
	p := &parser{
		cfg:     cfg,
		seen:    map[string]bool{},
		seenEnv: map[string]bool{},
	}
	p.directive(key, val, "")
	return nil
}
