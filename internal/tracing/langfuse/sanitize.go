package langfuse

import (
	"fmt"
	"strings"
)

const (
	maxSanitizedStringRunes = 16000
	base64PayloadThreshold  = 512
)

// SanitizeForTracing recursively strips inline base64 image payloads and caps
// excessively long strings so trace exports and evaluation rows stay bounded.
func SanitizeForTracing(v interface{}) interface{} {
	return sanitizeValue("", v)
}

func sanitizeValue(key string, v interface{}) interface{} {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case string:
		return sanitizeString(key, val)
	case map[string]interface{}:
		out := make(map[string]interface{}, len(val))
		for k, item := range val {
			out[k] = sanitizeValue(k, item)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(val))
		for i, item := range val {
			out[i] = sanitizeValue(key, item)
		}
		return out
	case []string:
		out := make([]string, len(val))
		for i, item := range val {
			out[i] = sanitizeString(key, item)
		}
		return out
	default:
		return v
	}
}

func sanitizeString(key, s string) string {
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "data:image/") && strings.Contains(lower, ";base64,") {
		return fmt.Sprintf("[image payload omitted, %d bytes]", len(s))
	}
	if isLikelyBase64Key(key) && len(s) > base64PayloadThreshold {
		return fmt.Sprintf("[binary payload omitted, %d bytes]", len(s))
	}
	runes := []rune(s)
	if len(runes) > maxSanitizedStringRunes {
		return string(runes[:maxSanitizedStringRunes]) + "... [truncated]"
	}
	return s
}

func isLikelyBase64Key(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	switch k {
	case "data", "data_uri", "data_url", "base64", "image_data", "image_base64", "bytes":
		return true
	}
	return strings.HasSuffix(k, "_base64") || strings.HasSuffix(k, "_data_uri")
}
