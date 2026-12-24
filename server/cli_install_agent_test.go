package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestCLIInstallAgent(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	cli, err := filepath.Abs("../cli/dumps")
	if err != nil {
		t.Fatal(err)
	}
	upstream := t.TempDir()
	for f, body := range map[string]string{"skills/dump-this/SKILL.md": "skill", "commands/dump-this.md": "cmd"} {
		p := filepath.Join(upstream, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, upstream, "init", "-q")
	gitIn(t, upstream, "add", "-A")
	gitIn(t, upstream, "commit", "-q", "-m", "fixture")
	gitIn(t, upstream, "tag", "v9.9.9")
	sha := gitIn(t, upstream, "rev-parse", "HEAD")

	standalone := t.TempDir()
	if err := os.MkdirAll(filepath.Join(standalone, "cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(cli)
	if err != nil {
		t.Fatal(err)
	}
	cliCopy := filepath.Join(standalone, "cli", "dumps")
	if err := os.WriteFile(cliCopy, body, 0o755); err != nil {
		t.Fatal(err)
	}

	run := func(script, home string, env []string, args ...string) (string, bool) {
		cmd := exec.Command("bash", append([]string{script}, args...)...)
		cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "XDG_CACHE_HOME=" + filepath.Join(home, ".cache")}, env...)
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	fixture := []string{"DUMPS_DUMP_THIS_REPO=file://" + upstream, "DUMPS_DUMP_THIS_TAG=v9.9.9", "DUMPS_DUMP_THIS_SHA=" + sha}

	t.Run("checkout com agents/ continua linkando o local", func(t *testing.T) {
		home := t.TempDir()
		out, ok := run(cli, home, nil, "install-agent", "all")
		if !ok || strings.Contains(out, "baixando") {
			t.Fatalf("não deveria baixar nada:\n%s", out)
		}
		got, err := os.Readlink(filepath.Join(home, ".claude", "skills", "dump-this"))
		if err != nil || !strings.HasSuffix(got, "agents/skills/dump-this") {
			t.Fatalf("symlink inesperado %q %v", got, err)
		}
	})

	t.Run("sem agents/ baixa o tag verificado e linka", func(t *testing.T) {
		home := t.TempDir()
		out, ok := run(cliCopy, home, fixture, "install-agent", "all")
		if !ok || !strings.Contains(out, "baixando v9.9.9") {
			t.Fatalf("esperava baixar:\n%s", out)
		}
		for _, l := range []string{".claude/skills/dump-this", ".codex/skills/dump-this"} {
			if _, err := os.Stat(filepath.Join(home, l, "SKILL.md")); err != nil {
				t.Fatalf("%s não resolve: %v", l, err)
			}
		}
		for _, l := range []string{".claude/commands/dump-this.md", ".codex/prompts/dump-this.md"} {
			if b, err := os.ReadFile(filepath.Join(home, l)); err != nil || string(b) != "cmd" {
				t.Fatalf("%s: %q %v", l, b, err)
			}
		}
		out, ok = run(cliCopy, home, append([]string{"DUMPS_DUMP_THIS_REPO=file:///nao/existe"}, fixture[1:]...), "install-agent", "claude")
		if !ok || strings.Contains(out, "baixando") && !strings.Contains(out, "aviso:") {
			t.Fatalf("segunda execução deveria usar o cache offline:\n%s", out)
		}
	})

	t.Run("commit diferente do pin é recusado e não deixa nada", func(t *testing.T) {
		home := t.TempDir()
		env := []string{"DUMPS_DUMP_THIS_REPO=file://" + upstream, "DUMPS_DUMP_THIS_TAG=v9.9.9", "DUMPS_DUMP_THIS_SHA=0000000000000000000000000000000000000000"}
		out, ok := run(cliCopy, home, env, "install-agent", "all")
		if ok || !strings.Contains(out, "não é o esperado") {
			t.Fatalf("deveria recusar:\n%s", out)
		}
		if _, err := os.Lstat(filepath.Join(home, ".claude", "skills", "dump-this")); err == nil {
			t.Fatal("criou symlink apesar da recusa")
		}
	})

	t.Run("tag inexistente falha sem symlink pendente", func(t *testing.T) {
		home := t.TempDir()
		env := []string{"DUMPS_DUMP_THIS_REPO=file://" + upstream, "DUMPS_DUMP_THIS_TAG=v0.0.0", "DUMPS_DUMP_THIS_SHA=" + sha}
		out, ok := run(cliCopy, home, env, "install-agent", "all")
		if ok || !strings.Contains(out, "não consegui baixar") {
			t.Fatalf("deveria falhar:\n%s", out)
		}
		if _, err := os.Lstat(filepath.Join(home, ".codex", "skills", "dump-this")); err == nil {
			t.Fatal("deixou symlink")
		}
	})

	t.Run("symlink pendente antigo é reapontado", func(t *testing.T) {
		home := t.TempDir()
		stale := filepath.Join(home, ".claude", "skills", "dump-this")
		if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/nao/existe/agents/skills/dump-this", stale); err != nil {
			t.Fatal(err)
		}
		if _, ok := run(cliCopy, home, fixture, "install-agent", "claude"); !ok {
			t.Fatal("deveria reapontar")
		}
		if _, err := os.Stat(filepath.Join(stale, "SKILL.md")); err != nil {
			t.Fatalf("continua pendente: %v", err)
		}
	})

	t.Run("não sobrescreve arquivo real", func(t *testing.T) {
		home := t.TempDir()
		real := filepath.Join(home, ".claude", "commands", "dump-this.md")
		if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(real, []byte("meu"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, ok := run(cliCopy, home, fixture, "install-agent", "claude")
		if ok || !strings.Contains(out, "não vou sobrescrever") {
			t.Fatalf("deveria recusar:\n%s", out)
		}
		if b, _ := os.ReadFile(real); string(b) != "meu" {
			t.Fatal("sobrescreveu")
		}
	})
}
