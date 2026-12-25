package cli

import (
	"fmt"
	"path/filepath"

	"github.com/CarlosDanielDev/aiacc/internal/config"
	"github.com/CarlosDanielDev/aiacc/internal/provider"
	"github.com/CarlosDanielDev/aiacc/internal/session"
	"github.com/spf13/cobra"
)

func newResumeDirCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "resume-dir <session-id>",
		Short: "Print the config dir that owns a Claude session id",
		Long: "Probe claude's default config dir, then every claude profile's, for the " +
			"transcript of this session id — the exact match `claude --resume <id>` needs — " +
			"and print the absolute dir that has it, for scripts that resume outside a " +
			"launcher:\n\n" +
			"  cd <session-cwd> && CLAUDE_CONFIG_DIR=$(aiacc resume-dir <id>) claude --resume <id>\n\n" +
			"The claude resume shim `aiacc setup` installs runs this same probe on every " +
			"bare `claude --resume`, so scripts normally need neither this command nor the " +
			"env var.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := configPath()
			if err != nil {
				return err
			}
			c, err := config.Load(path)
			if err != nil {
				return err
			}
			def, err := provider.ExpandHome(provider.Presets["claude"].BaseDir)
			if err != nil {
				return err
			}
			def = filepath.Clean(def)
			dirs := append([]string{def}, resumeDirsOf(c)...)
			dir := session.OwnerDir(args[0], dirs)
			if dir == "" {
				return fmt.Errorf("no session %q in %s or in %d profile dir(s)",
					args[0], tildeize(def), len(dirs)-1)
			}
			// Absolute on stdout: the line is machine-consumed, and a literal ~
			// in CLAUDE_CONFIG_DIR is a dir claude would not find.
			fmt.Fprintln(cmd.OutOrStdout(), dir)
			return nil
		},
	}
}

// resumeDirsOf is claudeDirs' plain dir list, for probing.
func resumeDirsOf(c *config.Config) []string {
	rds := claudeDirs(c)
	out := make([]string, len(rds))
	for i, rd := range rds {
		out[i] = rd.Dir
	}
	return out
}
