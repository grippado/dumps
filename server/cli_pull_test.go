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
			if os.Getenv("CI") == "true" {
				t.Fatalf("sem %s no PATH do CI", tool)
			}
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
	l.env = []string{"HOME=" + l.home, "PATH=" + os.Getenv("PATH"), "DUMPS_CONFIG=" + filepath.Join(base, "none"), "DUMPS_CHROME=" + fake, "DUMPS_MACHINE=lab", "DUMPS_SERVICE=none"}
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
	os.Chmod(filepath.Join(l.home, "src", "site", "assets", "x.txt"), 0o600)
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
		expect(t, out, "destino local: "+l.local+" "+l.localURL, "aaa", "bbb", "ccc", "arquivado", "Beta travado", "nada foi gravado")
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
		for path, want := range map[string]os.FileMode{
			filepath.Join(l.local, "dumps", "ccc", "assets", "x.txt"): 0o644,
			filepath.Join(l.local, "dumps", "ccc", "assets"):          0o755,
		} {
			if st, err := os.Stat(path); err != nil || st.Mode().Perm() != want {
				t.Fatalf("%s: modo %v, queria %v (%v)", path, st.Mode().Perm(), want, err)
			}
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
			{"--force não vale com --all", []string{"pull", "--all", "--force", "--from", "remote", "--to", "local"}},
			{"id inválido", []string{"pull", "../x", "--from", "remote", "--to", "local"}},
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
		out, code := l.run("pull", "ccc", "--from", "remote", "--dry", "--to", "local")
		if code != 0 {
			t.Fatalf("--dry saiu %d:\n%s", code, out)
		}
		expect(t, out, "aviso: o dumpsd local não tem 'unprepare'", "nada foi gravado")
		out, code = l.run("pull", "ccc", "--from", "remote", "--to", "local")
		if code != 4 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "unprepare", "install-dumpsd")
		if l.hasDump(l.local, "ccc") {
			t.Fatal("gravou apesar do erro")
		}
	})
}

func (l *pullLab) editManifest(root, id string, edit func(m map[string]any)) {
	l.t.Helper()
	m := l.manifest(root, id)
	edit(m)
	b, err := json.Marshal(m)
	if err != nil {
		l.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dumps-meta", id+".json"), b, 0o644); err != nil {
		l.t.Fatal(err)
	}
}

func (l *pullLab) dropRemote(ids ...string) {
	l.t.Helper()
	for _, id := range ids {
		os.Remove(filepath.Join(l.remote, "dumps-meta", id+".json"))
		os.RemoveAll(filepath.Join(l.remote, "dumps", id))
	}
}

func (l *pullLab) publishRemote(id, body string) {
	l.t.Helper()
	l.mustRun("publish", l.source(id+".html", body), "--id", id, "--to", "remote")
}

func TestCLIPullPartialFailureAndHostileRemote(t *testing.T) {
	l := newPullLab(t)
	page := func(n string) string {
		return "<html><head><title>T" + n + "</title></head><body><p>corpo " + n + "</p></body></html>"
	}

	t.Run("falha de leitura de um id não derruba o lote (saída 4)", func(t *testing.T) {
		for _, id := range []string{"p1", "p2", "p3"} {
			l.publishRemote(id, page(id))
		}
		if err := os.RemoveAll(filepath.Join(l.remote, "dumps", "p2")); err != nil {
			t.Fatal(err)
		}
		out, code := l.run("pull", "--all", "--from", "remote", "--to", "local")
		if code != 4 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "falhou: p2", "2 trazido(s)", "1 falha(s)")
		if !l.hasDump(l.local, "p1") || !l.hasDump(l.local, "p3") || l.hasDump(l.local, "p2") {
			t.Fatalf("estado local inesperado:\n%s", out)
		}
		l.dropRemote("p2")
	})

	t.Run("falha de conexão de um id sai 3 e os outros ficam", func(t *testing.T) {
		for _, id := range []string{"q1", "q2", "q3"} {
			l.publishRemote(id, page(id))
		}
		realRsync, err := exec.LookPath("rsync")
		if err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(l.home, "fakebin")
		os.MkdirAll(bin, 0o755)
		os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\necho \"$*\" >>\""+filepath.Join(bin, "ssh.log")+"\"\nwhile [ $# -gt 0 ]; do case \"$1\" in -o) shift 2;; -*) shift;; *) break;; esac; done\nshift\nexec bash -c \"$1\"\n"), 0o755)
		os.WriteFile(filepath.Join(bin, "rsync"), []byte("#!/bin/sh\nargs=\"\"\nwhile [ $# -gt 2 ]; do case \"$1\" in -e) shift 2;; *) args=\"$args $1\"; shift;; esac; done\nsrc=\"$1\"; dst=\"$2\"\ncase \"$src\" in */dumps/q2/*) exit 255;; esac\nexec "+realRsync+" $args \"${src#*:}\" \"$dst\"\n"), 0o755)
		l.mustRun("dest", "add", "viassh", "--url", "http://127.0.0.1:18703", "--host", "fakehost", "--root", l.remote)
		env := l.env
		l.env = append(append([]string{}, env...), "PATH="+bin+":"+os.Getenv("PATH"))
		out, code := l.run("pull", "--all", "--from", "viassh", "--to", "local")
		l.env = env
		if code != 3 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		logged, _ := os.ReadFile(filepath.Join(bin, "ssh.log"))
		expect(t, string(logged), "ServerAliveInterval=15", "ServerAliveCountMax=4", "BatchMode=yes")
		expect(t, out, "conexão com o servidor caiu", "falhou: q2", "2 trazido(s)", "1 falha(s)")
		if !l.hasDump(l.local, "q1") || !l.hasDump(l.local, "q3") || l.hasDump(l.local, "q2") {
			t.Fatalf("estado local inesperado:\n%s", out)
		}
		l.dropRemote("q2")
	})

	t.Run("falha ao ler a lista de manifests: conexão sai 3, falha remota sai 4", func(t *testing.T) {
		bin := filepath.Join(l.home, "listbin")
		os.MkdirAll(bin, 0o755)
		mode := filepath.Join(bin, "mode")
		os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\nwhile [ $# -gt 0 ]; do case \"$1\" in -o) shift 2;; -*) shift;; *) break;; esac; done\nshift\ncase \"$1\" in *'dumps-meta/*.json'*) m=$(cat \""+mode+"\" 2>/dev/null); [ \"$m\" = down ] && exit 255; [ \"$m\" = fail ] && exit 1;; esac\nexec bash -c \"$1\"\n"), 0o755)
		l.mustRun("dest", "add", "listfail", "--url", "http://127.0.0.1:18705", "--host", "fakehost", "--root", l.remote)
		env := l.env
		l.env = append(append([]string{}, env...), "PATH="+bin+":"+os.Getenv("PATH"))
		defer func() { l.env = env }()
		for _, tc := range []struct {
			mode, want string
			code       int
		}{{"down", "conexão com o servidor caiu", 3}, {"fail", "falha ao ler os manifests", 4}} {
			os.WriteFile(mode, []byte(tc.mode), 0o644)
			out, code := l.run("pull", "--all", "--from", "listfail", "--to", "local")
			if code != tc.code {
				t.Fatalf("%s: saiu %d, queria %d:\n%s", tc.mode, code, tc.code, out)
			}
			expect(t, out, tc.want)
		}
	})

	t.Run("manifest com url fora do formato ou que não bate com o HTML falha só aquele id", func(t *testing.T) {
		pwned := filepath.Join(l.home, "pwned-by-manifest")
		for _, id := range []string{"u1", "u2", "u3"} {
			l.publishRemote(id, page(id))
		}
		l.editManifest(l.remote, "u1", func(m map[string]any) { m["url"] = "http://127.0.0.1:18701/u1/'; touch " + pwned })
		l.editManifest(l.remote, "u2", func(m map[string]any) { m["url"] = "http://127.0.0.1:18799/u2/" })
		out, code := l.run("pull", "--all", "--from", "remote", "--to", "local")
		if code != 4 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "falhou: u1 (url do manifest fora do formato esperado)", "falhou: u2 (restou barra", "1 trazido(s)", "2 falha(s)")
		if strings.Contains(out, "trazido: u1") || strings.Contains(out, "trazido: u2") {
			t.Fatalf("anunciou um id que falhou:\n%s", out)
		}
		if l.hasDump(l.local, "u1") || l.hasDump(l.local, "u2") || !l.hasDump(l.local, "u3") {
			t.Fatal("estado local inesperado")
		}
		if _, err := os.Stat(pwned); err == nil {
			t.Fatal("a url do manifest executou comando")
		}
		l.dropRemote("u1", "u2")
	})

	t.Run("dump que cita as strings da barra no conteúdo é trazido", func(t *testing.T) {
		body := `<html><head><title>Cita</title></head><body><p>veja /_/dumps-bar.js</p><script>var a = '<dumps-bar></dumps-bar><dumps-footer></dumps-footer>';</script><!-- <dumps-bar dump-title="x"></dumps-bar> --></body></html>`
		l.publishRemote("k1", body)
		out := l.mustRun("pull", "k1", "--from", "remote", "--to", "local")
		expect(t, out, "trazido: k1")
		got := l.page(l.local, "k1")
		expect(t, got, "veja /_/dumps-bar.js", "var a = '<dumps-bar></dumps-bar><dumps-footer></dumps-footer>';", `<!-- <dumps-bar dump-title="x"></dumps-bar> -->`)
		if strings.Contains(got, "18701") {
			t.Fatalf("o HTML trouxe a identidade do remoto:\n%s", got)
		}
	})

	t.Run("og:url do autor não deixa lixo do remoto", func(t *testing.T) {
		l.publishRemote("o1", `<html><head><meta property="og:url" content="https://autor.example/canonico"><title>O1</title></head><body>o1</body></html>`)
		l.mustRun("pull", "o1", "--from", "remote", "--to", "local")
		got := l.page(l.local, "o1")
		if strings.Contains(got, "18701") || strings.Count(got, `og:url"`) != 1 || !strings.Contains(got, "https://autor.example/canonico") {
			t.Fatalf("HTML local:\n%s", got)
		}
	})

	t.Run("título e autor que parecem a flag --to, e controles de terminal", func(t *testing.T) {
		l.publishRemote("h1", page("h1"))
		l.publishRemote("h2", page("h2"))
		l.editManifest(l.remote, "h1", func(m map[string]any) {
			m["title"] = "--to"
			m["title_locked"] = true
			m["authors"] = []any{map[string]any{"name": "--to"}, map[string]any{"name": "-to"}, map[string]any{"name": "--to=x"}}
		})
		l.editManifest(l.remote, "h2", func(m map[string]any) {
			m["title"] = "\x1b[31mvermelho\x1b[0m\x07"
			m["title_locked"] = true
		})
		out := l.mustRun("pull", "h1", "h2", "--from", "remote", "--dry", "--to", "local")
		if strings.ContainsAny(out, "\x1b\x07") {
			t.Fatalf("a saída leva controle de terminal: %q", out)
		}
		expect(t, out, "[31mvermelho[0m")
		out = l.mustRun("pull", "h1", "h2", "--from", "remote", "--to", "local")
		if strings.ContainsAny(out, "\x1b\x07") {
			t.Fatalf("a saída leva controle de terminal: %q", out)
		}
		h1 := l.manifest(l.local, "h1")
		if !strings.Contains(h1["title"].(string), "--to") {
			t.Fatalf("título perdido: %v", h1["title"])
		}
		authors, _ := json.Marshal(h1["authors"])
		expect(t, string(authors), "--to", "-to", "--to=x")
		if strings.ContainsAny(l.manifest(l.local, "h2")["title"].(string), "\x1b\x07") {
			t.Fatal("o título local guardou controle de terminal")
		}
	})

	t.Run("symlink no conteúdo da origem não é copiado", func(t *testing.T) {
		l.publishRemote("s1", page("s1"))
		if err := os.Symlink("/etc/hosts", filepath.Join(l.remote, "dumps", "s1", "link")); err != nil {
			t.Fatal(err)
		}
		l.mustRun("pull", "s1", "--from", "remote", "--to", "local")
		if _, err := os.Lstat(filepath.Join(l.local, "dumps", "s1", "link")); err == nil {
			t.Fatal("o symlink da origem chegou ao local")
		}
	})

	t.Run("id inválido no remoto é avisado e pulado, e manifest que não é objeto falha limpo", func(t *testing.T) {
		os.WriteFile(filepath.Join(l.remote, "dumps-meta", "evil.json"), []byte(`{"id":"../x","title":"x"}`), 0o644)
		os.WriteFile(filepath.Join(l.remote, "dumps-meta", "esc.json"), []byte("{\"id\":\"bad\\u001b[2Jid\",\"title\":\"x\"}"), 0o644)
		l.publishRemote("w1", page("w1"))
		out, code := l.run("pull", "--all", "--from", "remote", "--to", "local")
		if code != 0 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "aviso: id inválido no remoto, ignorado", "trazido: w1")
		if strings.ContainsAny(out, "\x1b") {
			t.Fatalf("o aviso leva controle de terminal: %q", out)
		}
		os.Remove(filepath.Join(l.remote, "dumps-meta", "evil.json"))
		os.Remove(filepath.Join(l.remote, "dumps-meta", "esc.json"))
		os.WriteFile(filepath.Join(l.remote, "dumps-meta", "num.json"), []byte("1"), 0o644)
		out, code = l.run("pull", "--all", "--from", "remote", "--dry", "--to", "local")
		if code != 4 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "todo manifest precisa ser um objeto")
		os.Remove(filepath.Join(l.remote, "dumps-meta", "num.json"))
	})

	t.Run("id com quebra de linha no remoto não derruba o lote do --all", func(t *testing.T) {
		os.WriteFile(filepath.Join(l.remote, "dumps-meta", "nl.json"), []byte("{\"id\":\"abc\\n\",\"title\":\"x\"}"), 0o644)
		l.publishRemote("nl1", page("nl1"))
		out, code := l.run("pull", "--all", "--from", "remote", "--to", "local")
		os.Remove(filepath.Join(l.remote, "dumps-meta", "nl.json"))
		if code != 0 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "aviso: id inválido no remoto, ignorado", "trazido: nl1")
		if l.hasDump(l.local, "abc") {
			t.Fatal("criou abc")
		}
	})

	t.Run("force: o título do remoto vence sobre título travado no local", func(t *testing.T) {
		l.publishRemote("f1", page("f1"))
		l.mustRun("pull", "f1", "--from", "remote", "--to", "local")
		l.mustRun("edit", "f1", "--title", "Título travado no local", "--to", "local")
		if l.manifest(l.local, "f1")["title_locked"] != true {
			t.Fatal("fixture: o título local deveria estar travado")
		}
		l.mustRun("publish", l.source("f1b.html", page("f1")), "--id", "f1", "--to", "local")
		if l.manifest(l.local, "f1")["title"] != "Título travado no local" {
			t.Fatalf("fixture: o título local deveria ter ficado travado: %v", l.manifest(l.local, "f1")["title"])
		}
		l.mustRun("pull", "f1", "--from", "remote", "--force", "--to", "local")
		if got := l.manifest(l.local, "f1")["title"]; got != "Tf1" {
			t.Fatalf("o título do remoto não venceu: %v", got)
		}
	})

	t.Run("mesma raiz local com outra URL é a mesma instância", func(t *testing.T) {
		l.mustRun("dest", "add", "twin", "--url", "http://127.0.0.1:18704", "--host", "local", "--root", l.local)
		out, code := l.run("pull", "p1", "--from", "twin", "--to", "local")
		if code != 1 {
			t.Fatalf("saiu %d:\n%s", code, out)
		}
		expect(t, out, "mesma raiz local")
	})
}
