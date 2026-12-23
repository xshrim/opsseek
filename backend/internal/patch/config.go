// Package patch implements JSON Merge Patch for configuration objects.
package patch

import "maps"

func Config(current, changes map[string]any) map[string]any {
	result := maps.Clone(current)
	if result == nil {
		result = map[string]any{}
	}
	for key, value := range changes {
		if value == nil {
			delete(result, key)
			continue
		}
		if nested, ok := value.(map[string]any); ok {
			old, _ := current[key].(map[string]any)
			result[key] = Config(old, nested)
		} else {
			result[key] = value
		}
	}
	return result
}
