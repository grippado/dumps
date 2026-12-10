package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type pullLab struct {
	t                   *testing.T
	home, remote, local string
	remoteURL, localURL string
	env                 []string
	cli                 string
	dumpsd              string
}

func newPullLab(t *testing.T) *pullLab {
	t.Helper()
	for _, tool := range []string{"rsync", "jq", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("sem %s", tool)
		}
	}
	cli, err := filepath.Abs("../cli/dumps")
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	l := &pullLab{t: t, cli: cli, home: filepath.Join(base, "home"), remote: filepath.Join(base, "remote"), local: filepath.Join(base, "local"),
		remoteURL: "http://127.0.0.1:18701", localURL: "http://127.0.0.1:18702"}
	l.dumpsd = filepath.Join(base, "dumpsd")
	if out, err := exec.Command("go", "build", "-o", l.dumpsd, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	fake := filepath.Join(base, "chrome")
	os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	l.env = []string{"HOME=" + l.home, "PATH=" + os.Getenv("PATH"), "DUMPS_CONFIG=" + filepath.Join(base, "none"), "DUMPS_CHROME=" + fake, "DUMPS_MACHINE=lab"}
	for _, root := range []string{l.remote, l.local} {
		os.MkdirAll(filepath.Join(root, "bin"), 0o755)
		l.installDumpsd(root)
	}
	if out, code := l.run("dest", "add", "remote", "--url", l.remoteURL, "--host", "local", "--root", l.remote); code != 0 {
		t.Fatalf("dest add remote: %d %s", code, out)
	}
	if out, code := l.run("dest", "add", "local", "--url", l.localURL, "--host", "local", "--root", l.local); code != 0 {
		t.Fatalf("dest add local: %d %s", code, out)
	}
	return l
}

func (l *pullLab) installDumpsd(root string) {
	b, err := os.ReadFile(l.dumpsd)
	if err != nil {
		l.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin", "dumpsd"), b, 0o755); err != nil {
		l.t.Fatal(err)
	}
}

func (l *pullLab) run(args ...string) (string, int) {
	l.t.Helper()
	cmd := exec.Command("bash", append([]string{l.cli}, args...)...)
	cmd.Env = l.env
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		l.t.Fatal(err)
	}
	return string(out), code
}

func (l *pullLab) mustRun(args ...string) string {
	l.t.Helper()
	out, code := l.run(args...)
	if code != 0 {
		l.t.Fatalf("%v saiu %d:\n%s", args, code, out)
	}
	return out
}

func (l *pullLab) source(name, body string) string {
	p := filepath.Join(l.home, "src", name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		l.t.Fatal(err)
	}
	return p
}

func (l *pullLab) manifest(root, id string) map[string]any {
	l.t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "dumps-meta", id+".json"))
	if err != nil {
		l.t.Fatalf("manifest de %s: %v", id, err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		l.t.Fatal(err)
	}
	return m
}

func (l *pullLab) page(root, id string) string {
	l.t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "dumps", id, "index.html"))
	if err != nil {
		l.t.Fatalf("html de %s: %v", id, err)
	}
	return string(b)
}

func (l *pullLab) hasDump(root, id string) bool {
	_, err := os.Stat(filepath.Join(root, "dumps-meta", id+".json"))
	return err == nil
}

func expect(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Fatalf("faltou %q em:\n%s", w, out)
		}
	}
}

func TestCLIPull(t *testing.T) {
	l := newPullLab(t)
	alfa := l.source("alfa.html", "<html><head><title>Título Alfa</title></head><body><p>alfa v1</p></body></html>")
	l.mustRun("publish", alfa, "--id", "aaa", "--author", "Ada|https://example.com/ada", "--to", "remote")
	l.mustRun("publish", alfa, "--id", "bbb", "--title", "Beta travado", "--hidden", "--source", "agent", "--to", "remote")
	l.source("site/index.html", "<html><body><img src=\"assets/x.txt\"><p>site</p></body></html>")
	l.source("site/assets/x.txt", "asset")
	l.mustRun("publish", filepath.Join(l.home, "src", "site"), "--id", "ccc", "--no-footer", "--to", "remote")

	if l.hasDump(l.local, "aaa") {
		t.Fatal("o local já tinha aaa")
	}
	remoteAlfa := l.page(l.remote, "aaa")
	if strings.Count(remoteAlfa, "<dumps-bar") != 1 || !strings.Contains(remoteAlfa, l.remoteURL+"/aaa/") {
		t.Fatalf("o fixture remoto não tem a barra com a URL do remoto:\n%s", remoteAlfa)
	}

	t.Run("dry lista e não grava", func(t *testing.T) {
		out := l.mustRun("pull", "--all", "--from", "remote", "--dry", "--to", "local")
		expect(t, out, "aaa", "bbb", "ccc", "arquivado", "Beta travado", "nada foi gravado")
		if l.hasDump(l.local, "aaa") || l.hasDump(l.local, "bbb") {
			t.Fatal("--dry gravou no local")
		}
		if _, err := os.Stat(filepath.Join(l.local, "dumps", "aaa")); err == nil {
			t.Fatal("--dry criou a pasta do dump")
		}
	})

	t.Run("traz um com id, título e HTML sem barra duplicada", func(t *testing.T) {
		out := l.mustRun("pull", "aaa", "--from", "remote", "--to", "local")
		expect(t, out, "trazido: aaa", l.localURL+"/aaa/")
		m := l.manifest(l.local, "aaa")
		if m["id"] != "aaa" || m["title"] != "Título Alfa" || m["archived"] != false || m["title_locked"] != false {
			t.Fatalf("manifest local: %v", m)
		}
		authors, _ := json.Marshal(m["authors"])
		expect(t, string(authors), "Ada", "https://example.com/ada")
		page := l.page(l.local, "aaa")
		for _, tag := range []string{"<dumps-bar", "<dumps-footer"} {
			if strings.Count(page, tag) != 1 {
				t.Fatalf("%s deveria aparecer uma vez:\n%s", tag, page)
			}
		}
		if strings.Count(page, `og:url"`) != 1 || strings.Contains(page, "18701") || !strings.Contains(page, l.localURL+"/aaa/") {
			t.Fatalf("o HTML trouxe a identidade do remoto:\n%s", page)
		}
		expect(t, page, "<p>alfa v1</p>")
	})

	t.Run("pull repetido é idempotente", func(t *testing.T) {
		before := l.page(l.local, "aaa")
		bm, _ := os.ReadFile(filepath.Join(l.local, "dumps-meta", "aaa.json"))
		out := l.mustRun("pull", "aaa", "--from", "remote", "--to", "local")
		expect(t, out, "pular", "--force", "nada para trazer")
		am, _ := os.ReadFile(filepath.Join(l.local, "dumps-meta", "aaa.json"))
		if l.page(l.local, "aaa") != before || !bytes.Equal(bm, am) {
			t.Fatal("o pull repetido alterou o local")
		}
	})

	t.Run("id existente e divergente só com --force", func(t *testing.T) {
		alfa2 := l.source("alfa2.html", "<html><head><title>Título Alfa</title></head><body><p>alfa v2</p></body></html>")
		l.mustRun("publish", alfa2, "--id", "aaa", "--to", "remote")
		out := l.mustRun("pull", "aaa", "--from", "remote", "--to", "local")
		expect(t, out, "pular")
		if !strings.Contains(l.page(l.local, "aaa"), "alfa v1") {
			t.Fatal("sobrescreveu sem --force")
		}
		out = l.mustRun("pull", "aaa", "--from", "remote", "--force", "--to", "local")
		expect(t, out, "sobrescrever", "trazido: aaa")
		page := l.page(l.local, "aaa")
		if !strings.Contains(page, "alfa v2") || strings.Count(page, "<dumps-bar") != 1 {
			t.Fatalf("--force não trouxe a versão nova:\n%s", page)
		}
	})

	t.Run("--all traz só o que falta, arquivado chega arquivado", func(t *testing.T) {
		out := l.mustRun("pull", "--all", "--from", "remote", "--to", "local")
		expect(t, out, "trazido: bbb", "trazido: ccc", "2 trazido(s)")
		if strings.Contains(out, "aaa") || strings.Contains(out, "pular") {
			t.Fatalf("--all repetiu ou listou aaa, que já existe no local:\n%s", out)
		}
		b := l.manifest(l.local, "bbb")
		if b["archived"] != true || b["title"] != "Beta travado" || b["title_locked"] != true || b["source"] != "agent" {
			t.Fatalf("bbb: %v", b)
		}
		c := l.manifest(l.local, "ccc")
		if c["archived"] != false || c["footer"] != false || c["kind"] != "dir" {
			t.Fatalf("ccc: %v", c)
		}
		if got, err := os.ReadFile(filepath.Join(l.local, "dumps", "ccc", "assets", "x.txt")); err != nil || string(got) != "asset" {
			t.Fatalf("asset de pasta não veio: %v %q", err, got)
		}
		if strings.Contains(l.page(l.local, "ccc"), "<dumps-footer") {
			t.Fatal("ccc não tinha rodapé e ganhou um")
		}
		out = l.mustRun("pull", "--all", "--from", "remote", "--to", "local")
		expect(t, out, "nada para trazer")
		list := l.mustRun("list", "--to", "local")
		expect(t, list, "aaa", "bbb", "(arquivado)", "ccc")
	})

	t.Run("force traz o estado do remoto, inclusive desarquivado", func(t *testing.T) {
		l.mustRun("archive", "aaa", "--to", "local")
		if l.manifest(l.local, "aaa")["archived"] != true {
			t.Fatal("fixture: aaa deveria estar arquivado no local")
		}
		l.mustRun("pull", "aaa", "--from", "remote", "--force", "--to", "local")
		if l.manifest(l.local, "aaa")["archived"] != false {
			t.Fatal("o estado ativo do remoto não chegou")
		}
		l.mustRun("archive", "aaa", "--to", "remote")
		l.mustRun("pull", "aaa", "--from", "remote", "--force", "--to", "local")
		if l.manifest(l.local, "aaa")["archived"] != true {
			t.Fatal("o estado arquivado do remoto não chegou")
		}
	})

	t.Run("id inexistente no remoto", func(t *testing.T) {
		out, code := l.run("pull", "zzz", "aaa", "--from", "remote", "--force", "--to", "local")
		if code != 1 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "não existe em remote: zzz")
		if l.hasDump(l.local, "zzz") {
			t.Fatal("criou zzz")
		}
	})

	t.Run("validações de uso", func(t *testing.T) {
		for _, tc := range []struct {
			want string
			args []string
		}{
			{"uso: dumps pull", []string{"pull", "aaa", "--to", "local"}},
			{"uso: dumps pull", []string{"pull", "--from", "remote", "--to", "local"}},
			{"ou ids", []string{"pull", "aaa", "--all", "--from", "remote", "--to", "local"}},
			{"id inválido", []string{"pull", "A_B", "--from", "remote", "--to", "local"}},
			{"destino desconhecido", []string{"pull", "aaa", "--from", "nao-existe", "--to", "local"}},
			{"opção desconhecida", []string{"pull", "aaa", "--x", "--from", "remote", "--to", "local"}},
			{"mesma instância", []string{"pull", "aaa", "--from", "local", "--to", "local"}},
		} {
			out, code := l.run(tc.args...)
			if code != 1 || !strings.Contains(out, tc.want) {
				t.Fatalf("%v: saiu %d, queria %q:\n%s", tc.args, code, tc.want, out)
			}
		}
	})

	t.Run("destino que recebe precisa ser local", func(t *testing.T) {
		if out, code := l.run("dest", "add", "far", "--url", "http://far.example.com", "--host", "far-host"); code != 0 {
			t.Fatalf("%d %s", code, out)
		}
		out, code := l.run("pull", "aaa", "--from", "remote", "--to", "far")
		if code != 1 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "grava no dumps local", "DUMPS_HOST=far-host")
	})

	t.Run("https não lê", func(t *testing.T) {
		headers := filepath.Join(l.home, "headers")
		os.WriteFile(headers, []byte("X-Test: 1\n"), 0o600)
		conf := l.source("web.env", "DUMPS_URL=https://dumps.example.com\nDUMPS_TRANSPORT=https\nDUMPS_ADMIN_ORIGIN=https://admin.example.com\nDUMPS_HTTPS_HEADERS_FILE="+headers+"\n")
		l.mustRun("dest", "add", "web", "--config", conf)
		out, code := l.run("pull", "--all", "--from", "web", "--to", "local")
		if code != 1 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "DUMPS_TRANSPORT=https", "não consegue ler")
		env := l.env
		l.env = append(append([]string{}, env...), "DUMPS_TRANSPORT=https", "DUMPS_ADMIN_ORIGIN=https://admin.example.com", "DUMPS_HTTPS_HEADERS_FILE="+headers)
		out, code = l.run("pull", "aaa", "--from", "remote")
		l.env = env
		if code != 1 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "precisa de ssh")
	})

	t.Run("dumpsd local sem unprepare falha com dica e não grava", func(t *testing.T) {
		l.mustRun("rm", "ccc", "--to", "local")
		stub := "#!/bin/sh\ncase \"$1\" in version) echo stub;; capabilities) echo render serve apply prepare activate;; esac\n"
		bin := filepath.Join(l.local, "bin", "dumpsd")
		old, _ := os.ReadFile(bin)
		os.WriteFile(bin, []byte(stub), 0o755)
		defer os.WriteFile(bin, old, 0o755)
		out, code := l.run("pull", "ccc", "--from", "remote", "--to", "local")
		if code != 4 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "unprepare", "install-dumpsd")
		if l.hasDump(l.local, "ccc") {
			t.Fatal("gravou apesar do erro")
		}
	})
}
