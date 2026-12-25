package cli

import (
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/CarlosDanielDev/aiacc/internal/config"
	"github.com/CarlosDanielDev/aiacc/internal/provider"
	"github.com/CarlosDanielDev/aiacc/internal/shell"
)

// shimName is the command name the resume shim installs under. An account
// named claude owns the name instead: writeAllLaunchers runs first, and setup
// skips the shim.
const shimName = "claude"

// claudeDirs is the ordered dir list the resume shim probes: every account dir
// under a provider driven by claude's own env var, expanded and deduped, with
// claude's default dir left out — bare claude already finds those sessions, so
// a probe hit there is the passthrough case. Provider then account order, and
// each dir carries its launcher's launch args so a resumed session keeps the
// endpoint its launcher gives it.
func claudeDirs(c *config.Config) []shell.ResumeDir {
	def, _ := provider.ExpandHome(provider.Presets["claude"].BaseDir)
	def = filepath.Clean(def)
	var out []shell.ResumeDir
	seen := map[string]bool{}
	for _, pn := range slices.Sorted(maps.Keys(c.Providers)) {
		if env, _ := provider.EnvVar(c, pn); env != provider.Presets["claude"].EnvVar {
			continue
		}
		for _, an := range slices.Sorted(maps.Keys(c.Providers[pn].Accounts)) {
			dir, err := provider.AccountDir(c, pn, an)
			if err != nil {
				continue
			}
			dir = filepath.Clean(dir)
			if dir == def || seen[dir] {
				continue
			}
			seen[dir] = true
			out = append(out, shell.ResumeDir{Dir: dir, Args: provider.LaunchArgs(c, pn, an)})
		}
	}
	return out
}

// realClaude is the claude the shim must exec: the first executable named
// claude on PATH that is not an aiacc resume shim. Recording a shim as its own
// target would recurse. "" when PATH has no such claude — an alias-only
// install a /bin/sh script cannot see — and setup then skips the shim; doctor
// reports the state.
func realClaude() string {
	for _, p := range lookAll("claude") {
		if body, err := os.ReadFile(p); err == nil && shell.IsResumeShim(string(body)) {
			continue
		}
		return p
	}
	return ""
}

// accountNamed reports whether any provider registers an account with name.
func accountNamed(c *config.Config, name string) bool {
	for _, p := range c.Providers {
		if _, ok := p.Accounts[name]; ok {
			return true
		}
	}
	return false
}
