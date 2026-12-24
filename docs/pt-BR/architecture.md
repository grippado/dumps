# Arquitetura

O dumps tem três partes: um CLI em bash que roda na sua máquina, um binário Go (`dumpsd`) que roda no servidor e dois scripts de navegador que o `dumpsd` injeta nas páginas publicadas. O CLI só envia HTML cru. Tudo que altera o estado do servidor (injetar a barra, ativar, montar home e listagem) é feito pelo `dumpsd`, o único escritor.

## Componentes

| Parte | Onde | O que faz |
|-------|------|-----------|
| `cli/dumps` | sua máquina | Valida a origem, gera a miniatura, envia o HTML cru por ssh/rsync (ou copia local) e chama o `dumpsd` |
| `dumpsd` | servidor | `prepare` injeta barra, rodapé e Open Graph; `unprepare` tira tudo isso de volta (usado pelo `dumps pull`); `activate` troca um dump de forma atômica; `render` grava home e listagem; `apply` executa ações do admin pelo CLI; `serve` é a API HTTP do admin (veja [configuration.md](configuration.md)) |
| `web/dumps-bar.js` | navegador | Define `<dumps-bar>` (compartilhar, modo limpo) e `<dumps-footer>` (autores) |
| `web/dumps-ga.js` | navegador | Anexado à barra quando há `DUMPS_GA_ID`; carrega o GA4 e registra `share` e `dumps_clean_mode` |
| `agents/` | sua máquina | A skill `dump-this` e o comando `/dump-this`, ligados pelo `dumps install-agent` ([agent.md](agent.md)) |
| `site/` | GitHub Pages | A landing page do projeto, publicada em https://grippado.github.io/dumps/ |
| Proxy reverso | servidor | Serve `dumps/` ao público (exemplo de Caddy em `deploy/Caddyfile`) e o listener do admin |
| Túnel | servidor | Expõe o proxy na internet (exemplo de cloudflared em `deploy/cloudflared.yml`) |

Em produção, quem serve os arquivos é o proxy, e o `dumpsd serve` só atende a API do admin (`/_dumps/api/*`) e o `/healthz`. Num contêiner, o proxy é um sidecar no mesmo pod e o `dumpsd` mantém o bind em loopback, ou o `--listen-any` abre o bind quando o modo de auth verifica identidade ([container.md](container.md)). Com `--static --auth jwt --serve-dumps`, o `dumpsd` serve o `dumps/` por conta própria e autoriza cada leitura: um dump é legível pelo dono ou por um admin, e uma leitura negada é um 404 idêntico ao de um id inexistente (veja [security.md](security.md)). No modo local, o `dumps serve-local` liga `--static` e o `dumpsd` serve tudo no loopback, com os dumps e o admin em duas origens diferentes ([local.md](local.md)).

O CLI só envia para `dumps-staging/` e para arquivos temporários em `dumps-meta/`. O `dumpsd` é o único escritor da pasta pública `dumps/`, dos manifests e da listagem.

## Layout da raiz no servidor

Todos os caminhos são relativos a `DUMPS_ROOT` (padrão: a home do usuário ssh; no modo local, `~/.local/share/dumps`).

```text
bin/dumpsd                  o binário do servidor
dumps/                      pasta pública
  index.html                home (gravada pelo render)
  manifest.webmanifest      manifest do web app (gravado pelo render)
  <id>/                     uma pasta por dump
  _/dumps-bar.js            barra, rodapé e GA4 opcional, compartilhados por todos os dumps
  _/thumbs/<id>.jpg         miniaturas
  _/*.png, _/*.svg          favicon e ícones do app (gravados pelo render)
dumps-meta/
  <id>.json                 manifest de cada dump
  .site.json                configuração opcional do site (veja configuration.md)
  .render.lock              arquivo do flock
dumps-staging/              envios antes da ativação
admin/                      listagem privada (index.html), nome definido por listing_dir
```

O proxy público serve só `dumps/`. Os manifests, a área de staging e a pasta da listagem nunca ficam dentro dela. A pasta `_` guarda arquivos compartilhados e não pode ser um id de dump, porque ids precisam começar com letra ou número.

Um manifest tem este formato:

```json
{
  "v": 1,
  "id": "abc",
  "title": "My page",
  "kind": "file",
  "entry": "index.html",
  "source_name": "page.html",
  "bytes": 2048,
  "created": "2026-01-01T10:00:00-0300",
  "updated": "2026-01-01T10:00:00-0300",
  "url": "https://dumps.example.com/abc/",
  "machine": "laptop",
  "bar": true,
  "footer": true,
  "authors": [{ "name": "Ada Lovelace", "url": "https://example.com" }],
  "thumb": true,
  "archived": false,
  "title_locked": false,
  "source": "cli"
}
```

`kind` é `file` ou `dir`. `source` é `cli` ou `agent`: `dumps publish --source agent` grava `agent`, e republicar sem a flag mantém o valor anterior. Manifests gravados antes de esse campo existir não têm `source`. `thumb_v` só existe depois de um `dumps thumb`: ele dá versão ao link da imagem na home, porque ali o `updated` não muda. `thumb_auto` marca a capa genérica que o `dumpsd` desenha quando uma publicação por HTTPS ou MCP chega sem imagem. Um dump publicado por HTTPS também tem `publisher`, a identidade que o modo de login devolveu (veja [Fluxo do publish por HTTPS](#fluxo-do-publish-por-https)).

## Fluxo do publish

`dumps publish <arquivo|pasta>` faz o seguinte.

1. **Validação local.** A origem precisa existir e ser um arquivo `.html`/`.htm` ou uma pasta com `index.html`, não pode estar dentro de (nem conter) um caminho de `DUMPS_BLOCKED_PATHS`, e symlinks de uma pasta precisam ficar dentro dela. O id precisa casar com `^[a-z0-9][a-z0-9-]{0,62}$`.
2. **Preflight.** Confere `DUMPS_URL`, alcança o servidor (saída 3 se não), roda `bin/dumpsd version` (saída 4 se não existir, aviso se diferir do repositório) e roda `bin/dumpsd capabilities`. `prepare` e `activate` são obrigatórios (e `unprepare` para o `dumps pull`), senão saída 4 com a dica de rodar `dumps install-dumpsd`.
3. **Id.** Usa `--id` ou gera 10 caracteres aleatórios de `a-z2-7` e tenta até 3 vezes se o id estiver ocupado. Republicar com o mesmo id substitui o dump e mantém `created`, o estado de arquivado, o título renomeado e o `source`.
4. **Montar o pacote.** Copia o conteúdo para um diretório temporário (`rsync -aL`, sem `.DS_Store` e `.git/`), monta o `dumps-bar.js` (com o snippet do GA4 se houver `DUMPS_GA_ID`) e gera uma miniatura JPEG de 640 px com o Chrome headless. Se a miniatura falhar, o CLI avisa e a home usa um placeholder.
5. **Staging.** Limpa `dumps-staging/<id>` no servidor e envia o conteúdo para `dumps-staging/<id>/`, a barra para `dumps-staging/<id>.bar.tmp`, o manifest para `dumps-meta/.<id>.json.tmp` e a miniatura para `dumps-staging/<id>.thumb.tmp`. Nada público muda ainda.
6. **Prepare.** O `dumpsd prepare` lê uma especificação JSON do stdin e edita os arquivos em staging: injeta `<dumps-bar>` e a tag do script depois do `<body>`, `<dumps-footer>` antes do `</body>`, e as metatags Open Graph e Twitter card no `<head>`, em cada arquivo `.html`/`.htm` (arquivos UTF-16 são ignorados, tags já existentes são respeitadas). Também grava no manifest o total de bytes.
7. **Activate.** O CLI executa `dumpsd activate <id>`. Sob o lock, faz backup do conteúdo, do manifest, da barra e da miniatura atuais (`dumps-staging/<id>.old` e afins), renomeia o staging para `dumps/<id>`, move manifest, barra e miniatura para o lugar e refaz a home e a listagem. O lock é do próprio `dumpsd`, então o servidor não precisa do comando `flock` e um servidor macOS funciona.
8. **Rollback.** Se qualquer passo da troca ou do render falhar, o `activate` restaura os backups, remove as sobras do staging, refaz o render e sai com 4 ("versão anterior restaurada"). Em caso de sucesso, os backups são apagados.
9. **Resultado.** O CLI imprime a URL do dump: `<DUMPS_URL>/<id>/`.

Se o CLI falhar ou for interrompido antes da ativação, um trap apaga os arquivos do staging e avisa que nada mudou. Se a conexão cair durante a ativação, o CLI sai com 4 em estado incerto e pede para conferir com `dumps list`.

## Fluxo do publish por HTTPS

Com `DUMPS_TRANSPORT=https` o CLI nunca encosta no ssh. Ele valida a origem e gera a miniatura como acima, e envia um único pedido `multipart/form-data` para `<DUMPS_ADMIN_ORIGIN>/_dumps/api/publish` com o `tar.gz` do conteúdo, a miniatura opcional e uma parte JSON `fields`.

1. **Portões.** O servidor confere o login, o `POST`, o `Origin` exato e se o `serve --publish` está ligado (senão `404`). O upload tem teto de corpo, timeout total e timeout de ociosidade, definidos por pedido.
2. **Receber e extrair.** As partes vão em streaming para uma pasta própria do pedido, `dumps-staging/.upload-*`, e o pacote é extraído ali, fora do lock, com as checagens listadas em [configuration.md](configuration.md#publicar-por-https).
3. **Uma aquisição do lock.** Sob o lock, o servidor confere se a barra instalada existe (senão `409`), resolve o id (gerando um quando falta), lê o manifest anterior, monta ele mesmo o manifest e a spec do `prepare`, limpa sobras dos próprios nomes de staging, move o pacote para `dumps-staging/.pub-<id>` (não a pasta `<id>` que o publish por ssh usa), roda o `prepare` e depois ativa (o mesmo código de troca do ssh), com o mesmo backup e rollback.
4. **Resposta.** `{"ok":true,"id","url","bytes"}`.

A barra compartilhada `dumps/_/dumps-bar.js` nunca vem do pedido: ela roda dentro de todo dump, e uma credencial de publicação não pode conseguir trocá-la. O publish usa a barra já instalada, e o hash dela é o `?v=` da tag de script injetada. O manifest ganha um campo a mais, `publisher`, com a identidade autenticada; a home e a listagem não o mostram.

`dumps list`, `archive`, `unarchive`, `edit`, `thumb`, `rm`, `regen`, `pull`, `verify`, `install-dumpsd`, `rollback-dumpsd` e `serve-local` ainda precisam de ssh e se recusam a rodar neste transporte.

## Fluxo do pull

`dumps pull <id>...|--all --from <destino>` copia dumps de um destino remoto para o dumps local. É de um sentido e pontual: depois dele o local volta a ser a fonte.

1. **Ler a origem.** Um filho `dumps --to <destino>` lista os manifests (por ssh, ou de uma segunda raiz local) e, para os ids escolhidos, copia `dumps/<id>/` e o manifest para uma pasta temporária. Os ids vêm dos manifests remotos e são validados antes de entrar num caminho; symlinks não são copiados. Uma origem `https` é recusada (saída 1): esse transporte não tem endpoint de leitura.
2. **Planejar.** Contra os manifests locais: `--all` fica com os ids que faltam no local, um id explícito que já existe no local é pulado sem `--force`, e um id que não existe no remoto termina com saída 1 antes de gravar qualquer coisa. O `--dry` para aqui.
3. **Desfazer a injeção.** O disco da origem só guarda o HTML depois do `prepare` (barra, rodapé, Open Graph e a tag de script), não há cópia crua. O `dumpsd unprepare --dir <cópia> --url <url do manifest>` local remove exatamente o que o `prepare` escreve e que carrega a URL da origem, para o novo publish não empilhar uma segunda barra nem manter a URL remota no `og:url`. O CLI então confere o resultado: se o HTML ainda tem um elemento de barra ou rodapé injetado (que carrega um `dump-url`), a tag de script injetada, a URL da miniatura do remoto ou o `og:url` do remoto, aquele id falha e não é publicado.
4. **Publicar no local.** Cada id passa por `dumps publish --id <id>` na instância local (staging, `prepare`, `activate`, com o mesmo backup e rollback), com o título (quando foi definido à mão ou difere do `<title>` do HTML), `--no-bar`, `--no-footer`, autores e `source` do manifest remoto, e `--hidden` quando o remoto está arquivado. Quando o remoto está ativo e o dump local estava arquivado, o `dumps unarchive` vem em seguida. O `dumpsd` local é o único escritor; o CLI nunca grava manifest. A falha de um id (leitura ou publicação) é contada e o próximo id segue; a saída é 3 quando todas as falhas foram conexão perdida e 4 nos demais casos.

## Escritor único e lock

`render`, `activate`, o publish por HTTPS e toda ação do admin (`archive`, `unarchive`, `title`, `thumb`, `delete`) pegam um `flock` exclusivo em `dumps-meta/.render.lock` e esperam até 60 segundos. Isso serializa publicações e cliques de admin concorrentes. Home e listagem são gravadas num arquivo temporário na pasta de destino, sincronizadas e renomeadas, então o leitor nunca vê uma página pela metade. O `dumpsd` ignora SIGHUP, para que uma sessão ssh derrubada não o mate no meio da escrita.

O `render --no-lock` existe para quem já segura o lock. Não use no dia a dia.

Como usa `flock`, o `dumpsd` mira sistemas Unix (Linux, macOS, Android).

## Fluxo do admin

A página do admin é a listagem privada em `<DUMPS_LIST_URL>`. Em produção o padrão é `<DUMPS_URL>/_dumps/`, a menos que você defina `DUMPS_LIST_URL` com o host do admin. No modo local é `http://localhost:8091/_dumps/`. Os botões chamam `POST /_dumps/api/<archive|unarchive|title|delete>` com `{"id": "..."}` (mais `"title"` no caso de `title`).

1. O navegador chega ao host do admin. Sua camada de login (Cloudflare Access, Tailscale, ou um proxy OIDC ou IAP com `--auth jwt`) autentica o usuário.
2. O proxy encaminha `/_dumps/api/*` para o `dumpsd serve` em `127.0.0.1:8090` e serve `/_dumps/*` a partir da pasta da listagem.
3. O `dumpsd` confere a identidade, o header `Origin`, o tipo de conteúdo e o corpo ([auth.md](auth.md)), depois (com `--auth jwt`, o papel de quem chamou) altera o manifest sob o lock e refaz o render. Se o render falhar, o manifest anterior é restaurado.

No modo local não há proxy: o `dumpsd serve --auth none --static` (ou `--auth jwt --static --serve-dumps`) tem dois listeners, os dumps em `DUMPS_LISTEN` e o admin (listagem e API) em `DUMPS_ADMIN_LISTEN`. A API só aceita a origem do admin, então o JavaScript de um dump não consegue chamá-la.

Pelo terminal, `dumps archive|unarchive|edit|thumb|rm <id>` executa o `dumpsd apply` no servidor por ssh, em vez da API HTTP. Não passa pelo login, porque quem chega ali já tem ssh.

`archive` tira um dump da home mas mantém o link no ar. `delete` remove o conteúdo, o manifest e a miniatura.

Na listagem, um dump publicado com `--source agent` mostra o selo **do agente**. Se ele também estiver arquivado, o botão de alternância diz **Publicar** (em destaque) em vez de **Desarquivar**, e chama a mesma ação `unarchive`. Veja [agent.md](agent.md).

## O que roda onde

| Onde | O quê |
|------|-------|
| Sua máquina | `cli/dumps`, Chrome headless (miniaturas), a montagem da barra e da especificação JSON, `go build` do `dumpsd` (o `dumps install-dumpsd` compila para `DUMPS_TARGET`) |
| Sua máquina para o servidor | O envio (rsync sobre ssh) |
| Servidor | `dumpsd` (`prepare`, `activate`, `render`, `apply` como comandos curtos por ssh, mais o serviço `serve`), proxy reverso, túnel |
| Navegador | `dumps-bar.js` e o script da página do admin |
| Modo local | Tudo isso numa só máquina; o `dumpsd serve --auth none --static` substitui o proxy e o túnel |

O servidor precisa de `rsync` e de `bin/dumpsd`. Ele não precisa de Go, Chrome nem jq.

## Códigos de saída do CLI

| Código | Significado |
|--------|-------------|
| 0 | ok |
| 1 | Erro de uso ou de validação |
| 2 | Caminho bloqueado (`DUMPS_BLOCKED_PATHS`) |
| 3 | Servidor inalcançável. Com `DUMPS_TRANSPORT=https`: DNS, conexão ou TLS falharam, ou o tempo de conexão ou de TLS esgotou, então nada foi enviado |
| 4 | Falha remota. Com https: o servidor recusou ou falhou, ou a conexão caiu depois de o envio começar (estado incerto, confira a listagem). No `verify`: uma checagem falhou |
| 6 | Só no `verify`: nenhuma checagem falhou, mas uma checagem HTTP ficou inconclusiva porque a origem é protegida e não há credencial configurada. A instância não foi checada por inteiro, então isso não é aprovação |
| 130 | Interrompido (Ctrl-C) num publish https; os arquivos temporários são removidos |

`dumps pull` sai com 0 quando tudo foi feito ou pulado, 1 por erro de uso, origem `https` ilegível ou id inexistente no remoto, 3 ou 4 quando a lista de manifests não pode ser lida e, por id, 3 quando todas as falhas foram conexão perdida e 4 para qualquer outra falha de leitura ou de publicação (os que deram certo ficam). `dumps verify` sai com 0 quando as quatro checagens passam, 3 quando o ssh caiu (vale sobre 4 e 6, mesmo com falha HTTP), 4 quando uma checagem falhou (vale sobre 6) e 6 quando só sobram checagens HTTP inconclusivas. `install-dumpsd` e `rollback-dumpsd` também saem com 5 quando o binário foi trocado mas o `version` final falhou. O `dumpsd apply` usa 5 (ação aplicada, mas home e listagem não foram regeneradas; rode `dumps regen`) e 6 (o dump não existe). O CLI traduz os dois em mensagens.
