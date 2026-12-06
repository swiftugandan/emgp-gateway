package config

func validateState(errs *FieldErrors, c *Config) {
	if c == nil {
		return
	}
	switch c.State.Tasks.Store {
	case "memory", "":
	default:
		*errs = append(*errs, FieldError{Path: "state.tasks.store", Message: "unsupported store " + c.State.Tasks.Store, Hint: "M1 supports \"memory\" only."})
	}
	if c.State.Tasks.MaxTTL <= 0 {
		*errs = append(*errs, FieldError{Path: "state.tasks.max_ttl", Message: "must be a positive duration", Hint: "Use \"24h\"."})
	}
	if c.State.Events.CursorTTL <= 0 {
		*errs = append(*errs, FieldError{Path: "state.events.cursor_ttl", Message: "must be a positive duration", Hint: "Use \"24h\"."})
	}
	if env := c.State.Events.CursorKeysEnv; env != "" && !validEnvName(env) {
		*errs = append(*errs, FieldError{Path: "state.events.cursor_keys_env", Message: "must be a valid environment variable name", Hint: "Use EMGP_CURSOR_KEYS."})
	}
	for i := range c.Servers {
		validateExtensions(errs, i, c.Servers[i].Extensions)
	}
}

func validateExtensions(errs *FieldErrors, i int, ext Extensions) {
	prefix := pathf("servers[%d].extensions.events.delivery", i)
	for j, d := range ext.Events.Delivery {
		if d != "poll" {
			*errs = append(*errs, FieldError{
				Path:    pathf(prefix+"[%d]", j),
				Message: "unsupported events delivery " + d,
				Hint:    "M1 supports \"poll\" only.",
			})
		}
	}
}

func validEnvName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if i == 0 {
			if c != '_' && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
				return false
			}
			continue
		}
		if c != '_' && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}
