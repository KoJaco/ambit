package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// AddDriftIgnore appends glob to the drift_ignore list in config.json. It reports
// whether the list changed (false when the glob is already present). Invalid globs are
// rejected.
func (idx *Index) AddDriftIgnore(glob string) (bool, error) {
	return idx.addConfigGlob("drift_ignore", glob)
}

// AddSharedPath appends glob to the shared_paths list in config.json (false when present).
func (idx *Index) AddSharedPath(glob string) (bool, error) {
	return idx.addConfigGlob("shared_paths", glob)
}

func (idx *Index) addConfigGlob(key, glob string) (bool, error) {
	glob = strings.TrimSpace(glob)
	if glob == "" || !doublestar.ValidatePattern(toSlash(glob)) {
		return false, fmt.Errorf("invalid glob %q", glob)
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	var current []string
	if data, err := os.ReadFile(filepath.Join(idx.arch(), "config.json")); err == nil {
		if obj, perr := parseObject(data); perr == nil {
			if raw, ok := obj[key]; ok && !isNull(raw) {
				// Refuse rather than overwrite a value we cannot interpret as a string list.
				if err := json.Unmarshal(raw, &current); err != nil {
					return false, fmt.Errorf("config.json: %s is not an array of strings; fix it before adding globs", key)
				}
			}
		}
	}
	for _, g := range current {
		if g == glob {
			return false, nil
		}
	}
	current = append(current, glob)
	return true, idx.setConfigKeysLocked(map[string]any{key: current})
}

// SetConfigKeys sets top-level config.json keys. A nil value removes the key. All other
// keys, including ones this version does not interpret, are preserved. The file is
// rewritten atomically with keys sorted and values not HTML-escaped.
func (idx *Index) SetConfigKeys(kv map[string]any) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.setConfigKeysLocked(kv)
}

func (idx *Index) setConfigKeysLocked(kv map[string]any) error {
	// Re-read from disk so edits made by another process (CLI, editor) are not lost.
	path := filepath.Join(idx.arch(), "config.json")
	obj := map[string]jsonRaw{}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if parsed, perr := parseObject(data); perr != nil {
			return fmt.Errorf("%s: %w", path, perr)
		} else if parsed != nil {
			obj = parsed
		}
	case !os.IsNotExist(err):
		return fmt.Errorf("%s: %w", path, err)
	}
	for k, v := range kv {
		if v == nil {
			delete(obj, k)
			continue
		}
		raw, err := rawOf(v)
		if err != nil {
			return fmt.Errorf("config key %q: %w", k, err)
		}
		obj[k] = raw
	}
	data, err = encodeObject(nil, nil, obj)
	if err != nil {
		return err
	}
	if err := writeAtomic(path, data); err != nil {
		return err
	}
	return idx.reload()
}

// configString reads an optional string config value. A non-string value is ignored with
// a warning.
func (idx *Index) configString(obj map[string]jsonRaw, key string) string {
	raw, ok := obj[key]
	if !ok || isNull(raw) {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		idx.warn("config.json", fmt.Sprintf("%s must be a string; ignoring", key))
		return ""
	}
	return s
}
