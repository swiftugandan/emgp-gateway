package introspection

import (
	"os"
	"strings"
)

func secretValue(envName, fileName string) (string, error) {
	if envName != "" {
		v, ok := os.LookupEnv(envName)
		if !ok {
			return "", fail(KindConfig, "introspection: client secret is not set")
		}
		v = strings.TrimRight(v, "\r\n")
		if v == "" {
			return "", fail(KindConfig, "introspection: client secret is empty")
		}
		return v, nil
	}
	if fileName == "" {
		return "", fail(KindConfig, "introspection: client secret reference is missing")
	}
	b, err := os.ReadFile(fileName)
	if err != nil {
		return "", fail(KindConfig, "introspection: client secret file is unreadable")
	}
	v := strings.TrimRight(string(b), "\r\n")
	if v == "" {
		return "", fail(KindConfig, "introspection: client secret is empty")
	}
	return v, nil
}
