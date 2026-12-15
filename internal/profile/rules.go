package profile

import "zlauncher/internal/meta"

type Env struct {
	OS       string // "linux" | "windows"
	Features map[string]bool
}

// Allowed evaluates Mojang-style rules against env.
// Empty rules allow; otherwise starts denied and the last matching rule wins.
func Allowed(rules []meta.Rule, env Env) bool {
	if len(rules) == 0 {
		return true
	}
	allowed := false
	for _, r := range rules {
		if ruleMatches(r, env) {
			allowed = r.Action == "allow"
		}
	}
	return allowed
}

func ruleMatches(r meta.Rule, env Env) bool {
	if r.OS != nil {
		if r.OS.Name != "" && r.OS.Name != env.OS {
			return false
		}
		if r.OS.Arch == "x86" {
			return false
		}
		// r.OS.Version is ignored per spec §7.5.
	}
	for k, want := range r.Features {
		if env.Features[k] != want {
			return false
		}
	}
	return true
}
