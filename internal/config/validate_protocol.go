package config

import "strings"

func validateProtocol(errs *FieldErrors, p Protocol) {
	for i, v := range p.SupportedVersions {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if !protocolVersionOK(v) {
			*errs = append(*errs, FieldError{
				Path:    pathf("protocol.supported_versions[%d]", i),
				Message: "must be an MCP protocol date (YYYY-MM-DD)",
				Hint:    "Use 2026-07-28.",
			})
		}
	}
}

func protocolVersionOK(v string) bool {
	if len(v) != 10 || v[4] != '-' || v[7] != '-' {
		return false
	}
	for _, i := range []int{0, 1, 2, 3, 5, 6, 8, 9} {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return true
}
