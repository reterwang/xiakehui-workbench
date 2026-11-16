package utils

import (
	"os"
	"strconv"
	"strings"
)

// NetworkAccessUnrestricted disables address-based network restrictions for
// internal deployments. Authentication, authorization, HTTP(S) validation,
// TLS verification, timeouts and credential handling remain unchanged.
func NetworkAccessUnrestricted() bool {
	enabled, err := strconv.ParseBool(strings.ToLower(strings.TrimSpace(os.Getenv("WEKNORA_NETWORK_UNRESTRICTED"))))
	return err == nil && enabled
}

// NetworkHostAllowed admits all hosts in unrestricted deployments, otherwise
// it uses the existing SSRF whitelist. Keep IsSSRFWhitelisted separate: some
// callers use that list to decide whether credentials may cross origins.
func NetworkHostAllowed(host string) bool {
	return NetworkAccessUnrestricted() || IsSSRFWhitelisted(host)
}
