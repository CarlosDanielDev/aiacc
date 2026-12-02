package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CarlosDanielDev/aiacc/internal/config"
	"github.com/CarlosDanielDev/aiacc/internal/shell"
	"github.com/CarlosDanielDev/aiacc/internal/tui"
)

// usrBins keeps /usr/bin and /bin reachable in a narrowed test PATH, so the
// shim's `exec env` and the stub's printf resolve.
var usrBins = strings.Join([]string{"/usr/bin", "/bin"}, string(os.PathListSeparator))

// shimFixture is a fake HOME with two launcher-managed claude accounts, one
// session seeded under each projects tree, and a stub claude recording what it
// was handed. Everything the shim does must resolve inside this HOME.
type shimFixture struct {
	home, bindir, stubDir, glm, work, rec string
	id1, id2                              string
	cfg                                   *config.Config
	cfgPath                               string
}

func newResumeFixture(t *testing.T) *shimFixture {
	t.Helper()
	f := &shimFixture{
		home:    t.TempDir(),
		id1:     "11111111-aaaa",
		id2:     "22222222-bbbb",
		glm:     filepath.Join(t.TempDir(), "claude-glm"),
		work:    filepath.Join(t.TempDir(), "claude-work"),
		stubDir: t.TempDir(),
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	f.cfg = &config.Config{Providers: map[string]config.Provider{"claude": {
		EnvVar:  "CLAUDE_CONFIG_DIR",
		Command: "claude",
		Accounts: map[string]config.Account{
			"glm":  {Dir: f.glm, Settings: filepath.Join(f.glm, "glm.json")},
			"work": {Dir: f.work},
		},
	}}}
	f.cfgPath = withTempConfig(t)
	if err := config.Save(f.cfgPath, f.cfg); err != nil {
		t.Fatal(err)
	}
	seed := func(dir, id string) {
		p := filepath.Join(dir, "projects", "proj", id+".jsonl")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	seed(f.glm, f.id1)
	seed(f.work, f.id2)
	// The stub claude records the env var and args it was handed, so a test
	// can read back exactly what a shim exec resolved to.
	if err := os.WriteFile(filepath.Join(f.stubDir, "claude"), []byte(
		"#!/bin/sh\nprintf 'ENV=%s\\nARGS=%s\\n' \"$CLAUDE_CONFIG_DIR\" \"$*\" > \"$SHIM_REC\"\n",
	), 0o755); err != nil {
		t.Fatal(err)
	}
	f.rec = filepath.Join(t.TempDir(), "seen")
	f.bindir = filepath.Join(f.home, ".local", "bin")
	if err := os.MkdirAll(f.bindir, 0o755); err != nil {
		t.Fatal(err)
	}
	return f
}

// setup runs doSetup with the stub dir ahead of the launcher bin on PATH, so
// realClaude records the stub.
func (f *shimFixture) setup(t *testing.T) tui.SetupResult {
	t.Helper()
	setPath(t, f.stubDir, f.bindir, usrBins)
	res, err := doSetup(f.cfgPath, false)
	if err != nil {
		t.Fatalf("doSetup: %v", err)
	}
	return res
}

func (f *shimFixture) runShim(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("/bin/sh", append([]string{filepath.Join(f.bindir, "claude")}, args...)...)
	env := os.Environ()
	env = append(env, "SHIM_REC="+f.rec, "CLAUDE_CONFIG_DIR=")
	cmd.Env = env
	if o, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("running shim %v: %v (%s)", args, err, o)
	}
	seen, err := os.ReadFile(f.rec)
	if err != nil {
		t.Fatal(err)
	}
	return string(seen)
}

// TestResumeFromOutsideTheLauncherFindsTheConfigDir pins issue #150's done
// criterion: a session resumed by the printed resume line — a bare `claude
// --resume <id>` — must land in the config dir that owns the id, with the
// account's launch args, while a run with nothing to resolve passes through.
func TestResumeFromOutsideTheLauncherFindsTheConfigDir(t *testing.T) {
	f := newResumeFixture(t)
	res := f.setup(t)
	if !slices.Contains(res.Names, "claude") {
		t.Fatalf("setup must install the resume shim, names = %v", res.Names)
	}
	shim := filepath.Join(f.bindir, "claude")
	body, err := os.ReadFile(shim)
	if err != nil || !shell.IsResumeShim(string(body)) {
		t.Fatalf("%s must be the resume shim: %v", shim, err)
	}
	if seen := f.runShim(t, "--resume", f.id1); !strings.Contains(seen, "ENV="+f.glm) ||
		!strings.Contains(seen, filepath.Join(f.glm, "glm.json")) ||
		!strings.Contains(seen, "--resume "+f.id1) {
		t.Errorf("resuming %s must exec claude in %s with its settings:\n%s", f.id1, f.glm, seen)
	}
	if seen := f.runShim(t, "--resume="+f.id2); !strings.Contains(seen, "ENV="+f.work) {
		t.Errorf("resuming %s must exec claude in %s:\n%s", f.id2, f.work, seen)
	}
	// Users who never resume from outside the launcher: passthrough unchanged.
	if seen := f.runShim(t); !strings.Contains(seen, "ENV=\n") {
		t.Errorf("a plain claude run must pass through untouched:\n%s", seen)
	}
	// Idempotent re-setup: the shim rewrites to itself.
	res2 := f.setup(t)
	if !slices.Contains(res2.Names, "claude") {
		t.Fatalf("re-setup must keep the shim, names = %v", res2.Names)
	}
}

func TestSetupSkipsShimWithoutProfileDirs(t *testing.T) {
	f := newResumeFixture(t)
	// Only claude's own default dir: bare claude already finds those sessions.
	f.cfg.Providers["claude"] = config.Provider{
		EnvVar:   "CLAUDE_CONFIG_DIR",
		Command:  "claude",
		Accounts: map[string]config.Account{"default": {Dir: filepath.Join(f.home, ".claude")}},
	}
	if err := config.Save(f.cfgPath, f.cfg); err != nil {
		t.Fatal(err)
	}
	res := f.setup(t)
	for _, n := range res.Names {
		if n == "claude" {
			t.Fatalf("no profile dirs, no shim: names = %v", res.Names)
		}
	}
	if _, err := os.Stat(filepath.Join(f.bindir, "claude")); !os.IsNotExist(err) {
		t.Fatalf("no shim may be written, got %v", err)
	}
}

func TestSetupSkipsShimWhenAnAccountOwnsTheName(t *testing.T) {
	f := newResumeFixture(t)
	accts := f.cfg.Providers["claude"].Accounts
	accts["claude"] = config.Account{Dir: filepath.Join(t.TempDir(), "claude-acct")}
	if err := config.Save(f.cfgPath, f.cfg); err != nil {
		t.Fatal(err)
	}
	f.setup(t)
	body, err := os.ReadFile(filepath.Join(f.bindir, "claude"))
	if err != nil {
		t.Fatal(err)
	}
	if !shell.IsLauncher(string(body)) || shell.IsResumeShim(string(body)) {
		t.Errorf("the account launcher must keep the claude name:\n%s", body)
	}
}

// ---- doctor: the Resume section -------------------------------------------

func TestCheckResumeNoProfiles(t *testing.T) {
	setPath(t, t.TempDir())
	if got := checkResume(&config.Config{}); got != nil {
		t.Errorf("no profiles, no findings, got %+v", got)
	}
}

// TestCheckResumeVerdicts walks the states the shim can be in and the verdict
// each must get.
func TestCheckResumeVerdicts(t *testing.T) {
	f := newResumeFixture(t)
	real := filepath.Join(f.stubDir, "claude")
	want, err := shell.ResumeShimScript(real, claudeDirs(f.cfg))
	if err != nil {
		t.Fatal(err)
	}
	writeShim := func(content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(f.bindir, "claude"), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	setShimFirst := func() { setPath(t, f.bindir, f.stubDir, usrBins) }

	// Current shim: OK, naming what it resolves.
	writeShim(want)
	setShimFirst()
	verdicts := checkResume(f.cfg)
	if len(verdicts) != 1 || verdicts[0].sev != sevOK || !strings.Contains(verdicts[0].text, "resume shim") {
		t.Fatalf("current shim must be OK, got %+v", verdicts)
	}

	// Stale: the config grew a dir the shim does not probe.
	third := filepath.Join(t.TempDir(), "claude-third")
	accts := f.cfg.Providers["claude"].Accounts
	accts["third"] = config.Account{Dir: third}
	if err := os.MkdirAll(filepath.Join(third, "projects", "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(third, "projects", "p", "3333.jsonl"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	f2 := checkResume(f.cfg)
	if len(f2) != 1 || f2[0].sev != sevWarn || !strings.Contains(f2[0].text, "stale") {
		t.Fatalf("a shim missing a dir is stale, got %+v", f2)
	}

	// The real claude behind the shim is gone: every claude run breaks.
	gone, err := shell.ResumeShimScript(filepath.Join(f.stubDir, "vanished"), claudeDirs(f.cfg))
	if err != nil {
		t.Fatal(err)
	}
	writeShim(gone)
	if f3 := checkResume(f.cfg); len(f3) != 1 || f3[0].sev != sevFail {
		t.Fatalf("a shim whose claude is gone is broken, got %+v", f3)
	}

	// No shim at all: the failure mode, with the fix.
	if err := os.Remove(filepath.Join(f.bindir, "claude")); err != nil {
		t.Fatal(err)
	}
	setPath(t, f.stubDir, f.bindir, usrBins)
	f4 := checkResume(f.cfg)
	if len(f4) != 1 || f4[0].sev != sevWarn || !strings.Contains(strings.Join(f4[0].detail, "\n"), "aiacc setup") {
		t.Fatalf("a missing shim must warn and name the fix, got %+v", f4)
	}

	// Installed but losing on PATH: never runs.
	writeShim(want)
	setPath(t, f.stubDir, f.bindir, usrBins)
	if f5 := checkResume(f.cfg); len(f5) != 1 || f5[0].sev != sevWarn || !strings.Contains(f5[0].text, "behind") {
		t.Fatalf("a shim behind claude must warn, got %+v", f5)
	}
}

func TestCheckResumeNoSessionsYet(t *testing.T) {
	f := newResumeFixture(t)
	os.RemoveAll(filepath.Join(f.glm, "projects"))
	os.RemoveAll(filepath.Join(f.work, "projects"))
	setPath(t, f.stubDir, f.bindir, usrBins)
	if fs := checkResume(f.cfg); len(fs) != 1 || fs[0].sev != sevOK || !strings.Contains(fs[0].text, "no sessions") {
		t.Fatalf("no sessions yet must be OK, got %+v", fs)
	}
}

func TestCheckResumeAccountOwnsTheName(t *testing.T) {
	f := newResumeFixture(t)
	accts := f.cfg.Providers["claude"].Accounts
	accts["claude"] = config.Account{Dir: filepath.Join(t.TempDir(), "x")}
	setPath(t, f.stubDir, f.bindir, usrBins)
	if fs := checkResume(f.cfg); len(fs) != 1 || fs[0].sev != sevWarn || !strings.Contains(fs[0].text, "owns the resume shim's name") {
		t.Fatalf("want the owns-the-name warning, got %+v", fs)
	}
}

func TestCheckResumeLeftoverShimWithoutProfiles(t *testing.T) {
	f := newResumeFixture(t)
	want, err := shell.ResumeShimScript(filepath.Join(f.stubDir, "claude"), claudeDirs(f.cfg))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.bindir, "claude"), []byte(want), 0o755); err != nil {
		t.Fatal(err)
	}
	f.cfg.Providers = map[string]config.Provider{}
	setPath(t, f.bindir, f.stubDir, usrBins)
	if fs := checkResume(f.cfg); len(fs) != 1 || fs[0].sev != sevWarn || !strings.Contains(fs[0].text, "no longer has") {
		t.Fatalf("a leftover shim must warn, got %+v", fs)
	}
}

// The shim is aiacc's but is not an account launcher: the orphan check must
// leave its verdict to the Resume section.
func TestOrphanLaunchersSkipsTheShim(t *testing.T) {
	binDir := t.TempDir()
	script, err := shell.ResumeShimScript("/bin/echo", []shell.ResumeDir{{Dir: "/d"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := orphanLaunchers(binDir, map[string]bool{}); got != nil {
		t.Errorf("the shim is not an orphan launcher, got %+v", got)
	}
}

// ---- aiacc resume-dir ------------------------------------------------------

func TestResumeDirCommand(t *testing.T) {
	f := newResumeFixture(t)
	setPath(t, f.stubDir, f.bindir, usrBins)
	run := func(args ...string) (string, error) {
		t.Helper()
		var out, errb bytes.Buffer
		cmd := newResumeDirCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&errb)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), err
	}
	if got, err := run(f.id1); err != nil || got != f.glm+"\n" {
		t.Fatalf("resume-dir %s = %q, %v; want %s", f.id1, got, err, f.glm)
	}
	if got, err := run(f.id2); err != nil || got != f.work+"\n" {
		t.Fatalf("resume-dir %s = %q, %v; want %s", f.id2, got, err, f.work)
	}
	// A session in claude's own default dir prints that dir — absolute, so a
	// script can set CLAUDE_CONFIG_DIR from it directly.
	def := filepath.Join(f.home, ".claude")
	p := filepath.Join(def, "projects", "proj", "dddddddd-dddd.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := run("dddddddd-dddd"); err != nil || got != def+"\n" {
		t.Fatalf("resume-dir of a default-dir session = %q, %v; want %s", got, err, def)
	}
	if _, err := run("deadbeef"); err == nil || !strings.Contains(err.Error(), "no session") {
		t.Fatalf("an unknown id must be refused, got %v", err)
	}
}
