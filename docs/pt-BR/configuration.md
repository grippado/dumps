# Configuração

O CLI lê chaves `DUMPS_*` do ambiente e de um arquivo de configuração. O `dumpsd` não lê arquivo: recebe tudo por flags.

## Onde o CLI lê a configuração

O CLI lê `$DUMPS_CONFIG`, que por padrão é `${XDG_CONFIG_HOME:-$HOME/.config}/dumps/config`. Comece pelo exemplo:

```bash
mkdir -p ~/.config/dumps
```

```bash
cp examples/config ~/.config/dumps/config
```

Regras:

- Uma chave por linha, no formato `DUMPS_CHAVE=valor`. Linhas que não casam com esse formato (comentários, vazias) são ignoradas.
- Aspas simples ou duplas ao redor do valor são removidas. `$HOME` e um `~/` inicial são expandidos.
- Não há comentário no fim da linha: tudo depois do `=` é valor.
- A variável de ambiente vence o arquivo. Uma chave já definida no ambiente não é sobrescrita pelo arquivo.
- O próprio `DUMPS_CONFIG` só pode vir do ambiente.

Para ver a configuração efetiva:

```bash
cli/dumps config
```

## Chaves do CLI

| Chave | Padrão | Significado |
|-------|--------|-------------|
| `DUMPS_HOST` | `local` | `local` publica na própria máquina. Qualquer outro valor é um host do `~/.ssh/config` |
| `DUMPS_ROOT` | local: `${XDG_DATA_HOME:-~/.local/share}/dumps`; remoto: a home do usuário ssh | Pasta no servidor que guarda `dumps/`, `dumps-meta/` e `bin/`. Não pode conter aspa simples |
| `DUMPS_URL` | local: `http://localhost:8090`; remoto: vazio (obrigatório) | URL base dos artefatos, pública por padrão ou restrita por uma policy externa de SSO/VPN; no formato `http(s)://host[:porta]`, sem caminho nem barra final |
| `DUMPS_LIST_URL` | local: `http://localhost:<porta de DUMPS_ADMIN_LISTEN>/_dumps/`; remoto: `$DUMPS_URL/_dumps/` | Onde fica a listagem privada (informativa, aparece no `dumps config`). Num host remoto o admin fica em outro hostname, então defina |
| `DUMPS_AUTHORS` | vazio | Autores do rodapé, `Nome\|URL`, vários separados por `;`. `--author` no `publish` substitui |
| `DUMPS_BLOCKED_PATHS` | vazio | Caminhos separados por `:`. Publicar o que estiver dentro deles, ou uma pasta que os contenha, termina com saída 2. Cada item expande o `~` por conta própria: `~` e `~/...` significam a sua home |
| `DUMPS_SITE` | vazio | Caminho de um `site.json`, enviado ao servidor no `install-dumpsd` (veja abaixo) |
| `DUMPS_SERVICE` | `none` | Serviço do admin a instalar: `none`, `termux-runit`, `systemd-user` ou `launchd` |
| `DUMPS_TARGET` | `linux/arm64` | `GOOS/GOARCH` do servidor remoto para o `install-dumpsd`. Ignorado no modo local (usa a própria máquina) |
| `DUMPS_LISTEN` | `127.0.0.1:8090` | Endereço do `dumpsd serve`. Precisa ser loopback (o CLI nunca passa `--listen-any`). No `serve-local` é o listener dos dumps |
| `DUMPS_ADMIN_LISTEN` | `127.0.0.1:8091` | Listener do admin no `dumps serve-local`. Precisa ser loopback e numa porta diferente de `DUMPS_LISTEN`. Não é usado por serviço |
| `DUMPS_ADMIN_ORIGIN` | vazio | Origem exata da página do admin (por exemplo `https://admin.example.com`). Obrigatória para instalar um serviço, e é a URL e o `Origin` do publish por https. O `serve-local` usa `http://localhost:<porta de DUMPS_ADMIN_LISTEN>` quando está vazia |
| `DUMPS_AUTH` | `access` | Modo de login do serviço instalado: `access`, `tailscale` ou `jwt`. Veja [auth.md](auth.md). `none` é recusado para serviço, e o `serve-local` sempre usa `none` por conta própria |
| `DUMPS_ACCESS_TEAM` | vazio | Domínio do time no Cloudflare (por exemplo `seutime.cloudflareaccess.com`). Obrigatório com `access` |
| `DUMPS_ACCESS_AUD` | vazio | Tag Application Audience (AUD) do app do admin no Access. Obrigatória com `access` |
| `DUMPS_TAILSCALE_ALLOW` | vazio | Logins permitidos com `tailscale`, separados por espaço. Vazio aceita qualquer login do tailnet |
| `DUMPS_JWT_ISSUER`, `DUMPS_JWT_AUDIENCE`, `DUMPS_JWT_JWKS_URL`, `DUMPS_HD` | vazio | Obrigatórias com `jwt`: `iss`, `aud`, a URL `https://` do JWKS e o domínio do Google Workspace |
| `DUMPS_JWT_HEADER`, `DUMPS_JWT_ALG`, `DUMPS_JWT_GROUPS_CLAIM` | vazio | Opcionais com `jwt`. Vazio vale o padrão do `dumpsd` (`Authorization`, `RS256`, `groups`) |
| `DUMPS_ROLE_PUBLISHER`, `DUMPS_ROLE_ADMIN`, `DUMPS_JWT_ALLOW` | vazio | E-mails ou `@grupo` separados por espaço, para `jwt`, uma flag `--role-publisher`, `--role-admin` ou `--allow` por item. Veja [auth.md](auth.md) |
| `DUMPS_GA_ID` | vazio | ID de medição do GA4 (`G-XXXXXXX`). Vazio desliga. Qualquer outro valor é recusado. Começa com consentimento negado e mostra um banner de aceite (ver security.md) |
| `DUMPS_TRANSPORT` | `ssh` | `ssh` (também o modo local) ou `https`. Com `https`, o `publish` envia o pacote para `DUMPS_ADMIN_ORIGIN` em vez de usar ssh. Veja [Publicar por HTTPS](#publicar-por-https) |
| `DUMPS_HTTPS_HEADERS_FILE` | vazio | Caminho de um arquivo com um cabeçalho HTTP por linha (por exemplo o par do service token do Cloudflare Access), enviado em todo publish por https e, quando definido, em toda requisição HTTP do `dumps verify`. Precisa ser arquivo comum com modo `0600`. Obrigatório com `https`, a menos que `DUMPS_HTTPS_LOGIN` esteja definida. O valor é um caminho: os segredos nunca vão na config, nos argumentos nem na saída do `dumps config` |
| `DUMPS_HTTPS_LOGIN` | vazio | `cloudflared` faz o `publish` por https usar a sua própria sessão do Cloudflare Access em vez de um arquivo de cabeçalhos: o CLI a pede ao `cloudflared access token` e a envia como `cf-access-token`. Entre antes com `cloudflared access login --quiet <DUMPS_ADMIN_ORIGIN>`; sem sessão válida o CLI para antes de enviar. Não combina com `DUMPS_HTTPS_HEADERS_FILE`, e o `dumps verify` não a usa |
| `DUMPS_PUBLISH` | `off` | `on` acrescenta `--publish` ao comando `dumpsd serve` escrito pelo `install-dumpsd` e executado pelo `serve-local`, então reinstalar o serviço mantém o endpoint de publicação por HTTPS. Veja [Publicar por HTTPS](#publicar-por-https). O `install-dumpsd` e o `rollback-dumpsd` leem o valor do destino em uso (`--to`): instalar com `off` reescreve a unit sem `--publish` e o endpoint passa a responder `404` (o CLI avisa quando a unit instalada ainda tem a flag e imprime `publish: on|off` no fim), `on` com `DUMPS_ADMIN_ORIGIN` na mesma origem de `DUMPS_URL` é recusado antes de qualquer troca, e o `rollback-dumpsd` recusa voltar a um binário sem `publish-https` enquanto a unit tem `--publish`. O `serve-local` com `on` expõe a publicação sem login no loopback (o CLI avisa), e `DUMPS_SERVICE=none` a ignora |
| `DUMPS_MACHINE` | `hostname -s` | Nome gravado no manifest e mostrado na listagem |
| `DUMPS_CHROME` | detecção automática | Caminho do Chrome ou Chromium usado nas miniaturas |

Os valores que vão para o serviço (a raiz resolvida, `DUMPS_LISTEN`, `DUMPS_URL`, `DUMPS_ADMIN_ORIGIN`, `DUMPS_ACCESS_TEAM`, `DUMPS_ACCESS_AUD`, cada login de `DUMPS_TAILSCALE_ALLOW` e toda chave de `jwt` acima) só podem ter letras, números e `: / . _ @ -`. Espaços, aspas e qualquer outro caractere fazem o `install-dumpsd` parar. `DUMPS_JWT_HEADER`, `DUMPS_JWT_ALG` e `DUMPS_HD` têm uma regra mais estrita, e as listas de `jwt` também aceitam `+`: veja a tabela em [auth.md](auth.md). `DUMPS_LISTEN` precisa começar com `127.0.0.1:` ou `localhost:`, a mesma regra do `dumpsd`, então o `install-dumpsd` recusa qualquer outro valor antes de escrever o serviço (`[::1]` também é recusado, porque `[` está fora dos caracteres permitidos).

### Publicar por HTTPS

```text
DUMPS_TRANSPORT=https
DUMPS_URL=https://dumps.example.com
DUMPS_ADMIN_ORIGIN=https://admin.example.com
DUMPS_HTTPS_HEADERS_FILE=~/.config/dumps/access-token.headers
```

O `dumps publish` monta um `tar.gz` do conteúdo (a mesma validação, `DUMPS_BLOCKED_PATHS`, checagem de symlinks, miniatura, título e autores do ssh; `.DS_Store`, `.git` e `._*` ficam de fora) e o envia com `curl` para `$DUMPS_ADMIN_ORIGIN/_dumps/api/publish`, com `Origin: $DUMPS_ADMIN_ORIGIN` e os cabeçalhos do arquivo. `DUMPS_ADMIN_ORIGIN` precisa ser exatamente o `--origin` do servidor, e precisa ser `https://` (`http://` só é aceito para `localhost` e `127.0.0.1`); o `curl` roda com `-q`, `--proto` restrito a esse esquema e `--max-redirs 0`, então um redirecionamento é erro e um `.curlrc` é ignorado. O `-H @arquivo` exige curl 7.55 ou mais novo. O servidor precisa do `dumpsd serve --publish` ([serve](#serve)). O CLI precisa de `curl`, `jq`, `tar` e Chrome para a miniatura, mas não de `ssh` nem de `rsync`.

Neste transporte só funcionam `publish`, `config`, `dest` e `install-agent`. Todos os outros verbos (`list`, `archive`, `unarchive`, `edit`, `thumb`, `rm`, `regen`, `pull`, `verify`, `install-dumpsd`, `rollback-dumpsd`, `serve-local`) terminam com saída 1 e uma mensagem, sem tentar ssh. Um arquivo de destino pode definir `DUMPS_TRANSPORT=https` e não precisa de `DUMPS_HOST`.

O arquivo de cabeçalhos precisa ter modo `0600` e só linhas `Nome: valor` (fim de linha LF, sem caracteres de controle). `Host`, `Origin`, `Content-Type`, `Content-Length`, `Transfer-Encoding` e `Expect` são recusados; o CLI informa o número da linha e nunca imprime uma linha.

Códigos de saída: 0 publicado, 1 validação ou falha local (inclusive o `curl` não conseguir ler o pacote ou o arquivo de cabeçalhos), 2 caminho bloqueado, 3 servidor inalcançável (DNS, conexão, tempo de conexão, TLS: nada foi enviado), 4 recusa ou falha do servidor, ou conexão que caiu depois de o envio começar (o estado fica incerto e a mensagem aponta para a listagem), 130 interrompido (Ctrl-C, os arquivos temporários são removidos). O envio tem teto de 900 segundos (`--max-time`). As respostas HTTP que o CLI trata:

| Status | Significado na mensagem |
|--------|-------------------------|
| 200 | Publicado. A URL precisa começar com `DUMPS_URL/` |
| 401, 403 | Credencial ou `Origin` recusados |
| 404 | Sem `--id`: `--publish` não está ligado nesse endereço. Com `--id`: ou isso, ou o id não está disponível para esta credencial. O servidor responde igual nos dois casos, então a mensagem cita os dois |
| 408 | Upload lento demais ou estourou o tempo total |
| 409 | A instância ainda não tem a barra |
| 413 | Acima dos limites de tamanho |
| 415 | `dumpsd` antigo, sem o endpoint |
| 503 | Já há quatro publicações em andamento |
| 3xx | Redirecionamento, em geral o login do Access: a credencial não passou |
| outros 4xx | Recusado, nada mudou |
| 5xx e outros | Estado incerto, confira a listagem |

O `DUMPS_GA_ID` é ignorado neste transporte (o CLI avisa): o snippet do GA4 mora na barra já instalada no servidor, e a home e a listagem regeneradas por um publish HTTPS continuam carregando o GA a partir dela.

Uma instância nova não tem `dumps/_/dumps-bar.js` e o endpoint nunca aceita a barra por HTTP, porque ela roda dentro de todo dump. Instale-a uma vez com um publish por ssh (o `dumps publish` por ssh a grava; o `install-dumpsd` não). Um destino só com transporte https não consegue instalá-la, então mantenha um segundo destino ssh para a mesma instância. Levá-la na imagem do contêiner é um item separado.

O CLI depende de `bash`, `curl`, `jq`, `rsync`, `python3` e `ssh` (para hosts remotos). O `go` é necessário para o `install-dumpsd`.

### Comandos do CLI

```text
dumps publish <arquivo.html|pasta> [--id <id>] [--title <texto>] [--author "Nome|URL"]... [--no-bar] [--no-footer] [--hidden] [--source cli|agent]
dumps list
dumps archive <id>
dumps unarchive <id>
dumps edit <id> --title <texto>
dumps thumb <id>... | <id> --image <jpg> | --missing
dumps rm <id>
dumps regen
dumps pull <id>... --from <destino> [--dry] [--force]
dumps pull --all --from <destino> [--dry] [--force]
dumps install-dumpsd
dumps serve-local
dumps config
dumps verify
dumps install-agent [claude|codex|all]
dumps dest list | add <nome> ... | rm <nome>
```

| Comando | O que faz |
|---------|-----------|
| `publish` | Publica um arquivo ou uma pasta. Exige `prepare` e `activate` no binário do servidor |
| `list` | Lista os dumps por data de atualização |
| `archive`, `unarchive` | Tira um dump da home sem tirar do ar, ou devolve |
| `edit` | Troca o título na home e na listagem. A barra dentro do HTML só muda no próximo publish |
| `thumb` | Copia o conteúdo de um dump publicado, fotografa a cópia na sua máquina e grava o resultado como miniatura, sem republicar. `--image` usa um JPEG 16:10 seu, `--missing` faz todos os dumps sem miniatura ou só com a capa genérica. Ele também atualiza as tags de prévia que o dumps pôs nas páginas. Conteúdo, datas, dono e estado na home não mudam. Exige `apply-thumb` no binário do servidor. Veja [Miniaturas](local.md#miniaturas) |
| `rm` | Apaga o conteúdo, o manifest e a miniatura |
| `regen` | Refaz a home e a listagem a partir dos manifests |
| `pull` | Traz para o dumps local os dumps que existem só num destino remoto, mantendo id, título e estado (arquivado ou não). Veja [Pull](#pull) |
| `install-dumpsd` | Roda os testes de Go, compila o `dumpsd` para o alvo, instala em `$DUMPS_ROOT/bin/dumpsd` (o anterior fica se o novo não rodar), guarda uma cópia do binário substituído como `$DUMPS_ROOT/bin/dumpsd.<versão>` (só a última), envia o `DUMPS_SITE` se houver e instala ou atualiza o serviço. Com `DUMPS_AUTH=jwt` e serviço, termina com saída 4 antes de trocar se o binário novo não tiver `auth-jwt` |
| `rollback-dumpsd` | Volta à cópia guardada pelo `install-dumpsd` e reinicia o serviço (com `DUMPS_SERVICE=none` não há o que reiniciar). Só reinicia: não reescreve a unit nem o plist. O binário substituído é guardado do mesmo jeito, então rodar de novo avança. Recusa (saída 4) voltar a um binário sem `auth-jwt` enquanto a unit instalada usar `--auth jwt`. Termina com saída 4 se ainda não há cópia ou se há mais de uma `bin/dumpsd.*` (deixe só a que quer restaurar), e com saída 5 se o binário foi trocado mas o `version` final falhou. Imprime a versão ativa no fim. |
| `serve-local` | Serve os dumps em `DUMPS_LISTEN` e o admin em `DUMPS_ADMIN_LISTEN`. Só com `DUMPS_HOST=local`. Veja [local.md](local.md) |
| `config` | Mostra a configuração efetiva: arquivo de config, host, raiz, URLs, serviço, alvo, auth, listeners, origem do admin, site, caminhos bloqueados, autores, máquina e GA |
| `verify` | Confere uma instância no ar e sai com código diferente de zero se alguma checagem falhar. Veja [Verificar uma instância](#verificar-uma-instância) |
| `dest` | Registra destinos de publicação com nome. Veja [Destinos](#destinos) |
| `install-agent` | Cria os symlinks da skill `dump-this` e do comando `/dump-this` para Claude Code, Codex ou os dois (padrão `all`). Veja [agent.md](agent.md) Quando o checkout não tem a pasta `agents/`, baixa o tag fixado do `dump-this` em `grippado/dump-this`, confere o commit contra o SHA fixado (saída 4 se diferir, nada é linkado) e guarda a cópia verificada em `~/.cache/dumps/dump-this/<sha>`. Recusa criar symlink pendente. |

Notas sobre o `publish`:

- `--hidden` publica já arquivado: o link funciona, mas o dump fica fora da home.
- `--source` aceita `cli` ou `agent` e é gravado como `source` no manifest. Sem a flag, republicar mantém a origem anterior, e um dump novo recebe `cli`.
- `--title` usa por padrão o `<title>` do HTML e, na falta, o nome do arquivo. Um título definido com `--title` ou `edit` é mantido nas publicações seguintes.
- Ids casam com `^[a-z0-9][a-z0-9-]{0,62}$`.

Os códigos de saída estão em [architecture.md](architecture.md#códigos-de-saída-do-cli).

### Pull

```text
dumps pull <id>... --from <destino> [--dry] [--force] [--to <destino local>]
dumps pull --all --from <destino> [--dry] [--force] [--to <destino local>]
```

Importação pontual de um destino remoto para o dumps local, para o local voltar a ser a fonte (não é sincronização nos dois sentidos). Traz o HTML publicado, o título, o id e o estado (arquivado ou não). Dump publicado como arquivo único continua arquivo único, dump de pasta mantém os outros arquivos, e dump arquivado no remoto chega arquivado.

- `--from <destino>` é obrigatório e nomeia um destino registrado ([Destinos](#destinos)) lido por ssh (ou uma segunda raiz local). `--to` escolhe o destino local que recebe os dumps, e sem ele vale a configuração padrão. Quem recebe precisa ter `DUMPS_HOST=local` e não pode ser a mesma instância do `--from` (mesma URL, ou a mesma raiz local).
- `--all` traz todo dump que existe no remoto e falta no local. Não pode ser misturado com ids, e `--force` é recusado com ele (liste os ids a sobrescrever). Um manifest remoto cujo id não casa com `^[a-z0-9][a-z0-9-]{0,62}$` é avisado e pulado, e um manifest que não seja um objeto com `id` em texto faz o verbo sair 4 antes de gravar qualquer coisa.
- `--dry` só imprime a instância que recebe (`destino local: <raiz> <url>`) e o que aconteceria (`trazer`, `sobrescrever` ou `pular` por id, com o estado e o título) e não grava nada.
- Sem `--force`, um id que já existe no local é pulado e a saída diz isso, com saída 0. Rodar o mesmo pull duas vezes não muda nada na segunda. Com `--force` o dump local é substituído pelo do remoto, inclusive o estado de arquivado, **sem backup**: o conteúdo, o título e o estado locais se perdem, então rode `--dry` antes para ver o plano. O título do remoto vence mesmo quando o título local estava travado (ele continua travado depois do pull).
- Um id que não existe no remoto termina com saída 1 antes de gravar qualquer coisa.

Como funciona: o CLI lê os manifests e a pasta de conteúdo de cada dump na origem, roda `dumpsd unprepare` numa cópia temporária para remover a barra, o rodapé e as tags Open Graph que o servidor remoto injetou (o disco remoto guarda só o arquivo injetado, não há cópia crua) e então publica essa cópia com `dumps publish --id <id>` na instância local. Assim o `dumpsd` local continua sendo o único escritor, a barra e as tags Open Graph são refeitas para a URL local, e a miniatura é gerada de novo. Um `--force` sobre um dump arquivado no local o desarquiva quando o remoto está ativo.

Título, autores e ids do remoto perdem os caracteres de controle de terminal antes de serem impressos ou repassados, e um título ou autor que seja exatamente `--to`, `--to=x` ou `-to` ganha um espaço na frente para não ser lido como a flag do destino. A cópia do conteúdo é feita sem symlinks e as permissões são normalizadas para 0755 nas pastas e 0644 nos arquivos. As chamadas ssh que leem a origem acrescentam `ServerAliveInterval=15` e `ServerAliveCountMax=4`. Depois do `unprepare`, um dump cujo HTML ainda tenha um elemento `<dumps-bar` ou `<dumps-footer` injetado (os que carregam um `dump-url`), a tag injetada `<script src="/_/dumps-bar.js?v=..." defer>`, a URL da miniatura do remoto ou o `og:url` do remoto falha (em geral a URL do manifest não bate com o HTML) e não é publicado. Um dump que só menciona esses nomes no próprio conteúdo (texto, scripts, comentários) é trazido normalmente.

Limites:

- Precisa de ssh (ou de uma raiz local) para ler a origem. Uma origem com `DUMPS_TRANSPORT=https` é recusada com saída 1: o endpoint HTTPS só aceita publicação e não expõe como ler um manifest nem o conteúdo cru, e ler a página servida traria a barra injetada. O verbo também é recusado quando o destino em uso é `https`.
- O `dumpsd` local precisa da capacidade `unprepare` (rode `dumps install-dumpsd` uma vez); o `--dry` avisa quando ela falta. O `unprepare` existe para a cópia temporária do pull, não para limpar dumps que já estão publicados.
- O título é passado ao publish local quando foi definido à mão no remoto ou difere do `<title>` do HTML, e nesse caso fica travado no local como todo título definido com `--title`.
- `created` e `machine` são os locais, não os do remoto. Se o dump remoto não tem autores, vale o padrão local (`DUMPS_AUTHORS`).
- A falha de um id não interrompe os outros: ela é contada, o resto segue, e a linha de resumo diz quantas falharam. Códigos de saída: 0 feito (ou nada a fazer), 1 uso ou validação (inclusive id inexistente no remoto), 3 quando todas as falhas foram conexão perdida, 4 para qualquer outra falha de leitura ou de publicação (as que deram certo ficam), e 3 ou 4 quando a própria lista de manifests não pode ser lida.

### Verificar uma instância

`dumps verify [--to <nome>]` serve de gate para um roteiro de promoção. Roda quatro checagens no destino e imprime uma linha por checagem: `ok` na saída padrão, e `falhou` ou `inconclusiva` no erro padrão. `inconclusiva` significa que a checagem HTTP não pôde rodar porque a origem é protegida (veja abaixo); não é falha do dump:

| Checagem | Passa quando |
|----------|--------------|
| `versão` | o binário instalado: `bin/dumpsd version` no servidor (por ssh, ou em `$DUMPS_ROOT` num host local) é igual à versão deste repositório, a mesma que o `install-dumpsd` grava |
| `home` | `$DUMPS_URL/` responde 200 |
| `manifesto` | `$DUMPS_URL/manifest.webmanifest` responde 200 com `application/manifest+json` e corpo JSON de objeto |
| `barra` | `$DUMPS_URL/_/dumps-bar.js` tem o mesmo conteúdo da barra que este CLI monta a partir de `web/dumps-bar.js` (mais o snippet do GA4 se `DUMPS_GA_ID` estiver definido), comparado pelo mesmo hash de 10 caracteres que vira o `?v=` |

Roda todas as checagens e então sai com:

| Saída | Significado |
|-------|-------------|
| 0 | as quatro checagens passaram |
| 3 | o servidor não respondeu por ssh. Vale sobre 4 e 6, mesmo quando uma checagem HTTP também falhou |
| 4 | ao menos uma checagem falhou, inclusive uma origem protegida que recusou a credencial configurada. Vale sobre 6 |
| 6 | nenhuma checagem falhou, mas uma ou mais checagens HTTP ficaram `inconclusiva`: a instância NÃO foi checada por inteiro e não está aprovada. Um roteiro de promoção registra isso como `parcial` |

Um problema na configuração local (sem `curl` ou `jq`, `DUMPS_GA_ID` inválido, arquivo de credencial com modo ou formato errado) sai com 1 antes de rodar qualquer checagem.

Atrás de Cloudflare Access, de uma VPN ou de `DUMPS_AUTH=jwt`, a origem pode responder `home`, `manifesto` e `barra` com um redirecionamento de login ou com 401 ou 403. O `verify` reconhece isso por heurística, não por prova: um 3xx cujo `Location` aponta para um host diferente do de `DUMPS_URL`, um 401, ou um 403 que traga o cabeçalho de resposta `WWW-Authenticate` ou `cf-access-*`. Um redirecionamento relativo ou para o mesmo host (por exemplo http para https no mesmo host), um 3xx sem `Location` e um 403 simples são falhas reais (saída 4). Sem credencial configurada, uma resposta reconhecida vira `inconclusiva` (saída 6, "a origem parece protegida por login (heurística): não foi possível verificar por HTTP") em vez de falha: a checagem `versão` por ssh continua valendo, e as HTTP não rodaram. Para rodá-las, defina `DUMPS_HTTPS_HEADERS_FILE` (ambiente ou config) com o mesmo tipo de arquivo do transporte https: arquivo comum com modo `0600` e um cabeçalho `Nome: valor` por linha. No `verify` o arquivo só é lido no transporte ssh, porque o `verify` recusa `DUMPS_TRANSPORT=https` (saída 1). Num destino só https o `verify` não roda: confira a instância por um destino ssh da mesma instância. O `verify` envia o arquivo em toda requisição HTTP, imprime uma linha `credencial: enviada para <host> (arquivo <caminho>)` antes das requisições (com `(difere do host do admin)` no fim quando o host difere do de `DUMPS_ADMIN_ORIGIN`), nunca imprime o conteúdo e nunca o recebe pelos argumentos. Ele só é enviado para `https://` ou para `http://localhost` e `http://127.0.0.1`, ao host de `DUMPS_URL`. Esse host pode diferir de `DUMPS_ADMIN_ORIGIN`, para o qual a credencial foi feita, então use só destinos cuja config você confia, como no `publish`. Com credencial configurada, uma resposta reconhecida é falha real (saída 4), porque a credencial pode estar errada ou vencida.

Limites:

- As checagens HTTP rodam da máquina que executa o CLI, nunca seguem redirecionamentos e só enviam credencial quando `DUMPS_HTTPS_HEADERS_FILE` está definido. Sem ele, um destino atrás de login (Access, Tailscale, SSO, `jwt`) deixa `home`, `manifesto` e `barra` como `inconclusiva` e a saída é 6, não 0.
- As checagens HTTP do `verify` rodam `curl -q`, então o seu `~/.curlrc` (um `cacert` de CA corporativa, um `proxy`) não vale para elas. Atrás de um proxy ou de uma CA assim elas podem falhar sem resposta (`000`) numa instância saudável.
- A barra só é gravada num publish. Numa instância nova, ou depois de um `install-dumpsd` com barra nova, `barra` reprova (404 ou hash diferente) até o próximo `dumps publish`. Páginas de dumps publicados antes mantêm o `?v=` antigo: não são inspecionadas, então nunca reprovam a checagem.
- `versão` lê o binário instalado, não o processo em execução: um serviço que não foi reiniciado ainda passa nela, porque nada expõe a versão que o processo em execução serve. `home`, `manifesto` e `barra` mostram que algo responde em `$DUMPS_URL` com o conteúdo esperado, não que o próprio `dumpsd` está rodando: um servidor web na frente pode servir esses arquivos com o serviço parado.
- Quando o repositório não tem versão para comparar (um checkout sem histórico git de `server/`, como um tarball), `versão` passa com o aviso de que nada foi comparado: ela só prova que há um `bin/dumpsd` instalado que responde `version`.
- Com `server/` sujo, a versão é `<hash do último commit em server/>-dirty.<checksum do conteúdo sujo>`, então `versão` só passa quando o binário instalado foi compilado do mesmo conteúdo sujo.

## Destinos

Um destino é um nome para uma config do CLI, para uma máquina publicar em mais de um servidor
dumps. A skill `dump-this` oferece todos os destinos registrados quando pergunta onde publicar.

```bash
dumps dest add time --config /caminho/para/time.conf
dumps dest add casa --url https://dumps.example.com --host local --root /caminho/para/dumps
dumps dest list
dumps publish pagina.html --to time --title "Relatório semanal"
dumps dest rm casa
```

`dest add --config` aponta para um arquivo de config existente, que precisa definir `DUMPS_HOST` e
`DUMPS_URL`. `dest add --url` grava um novo e exige `--host` (um host ssh ou `local`). Um destino `local`, nas
duas formas, também precisa de raiz absoluta, para dois nomes nunca dividirem um armazenamento por
acidente. A URL não tem caminho.
As entradas ficam em `$XDG_CONFIG_HOME/dumps/destinations/<nome>.conf` (padrão `~/.config`). Os
nomes usam minúsculas, números, ponto e hífen; `artifact`, `auto`, `chatgpt`, `claude`, `dumps`, `file`, `native` e `sites` são reservados.
`dest list` mostra nome, URL e host, separados por tab. `dest rm` só esquece o nome.

`--to <nome>` vale para qualquer comando, menos `dest`, antes ou depois dele. O arquivo do destino manda: são
ignorados do ambiente `DUMPS_HOST`, `DUMPS_ROOT`, `DUMPS_URL`, `DUMPS_LIST_URL`, `DUMPS_SITE`,
`DUMPS_GA_ID` e as chaves de serviço, escuta, admin e auth. `DUMPS_AUTHORS` e `DUMPS_MACHINE` do
ambiente continuam valendo, e os autores vêm da config padrão quando o destino não define nenhum. `DUMPS_BLOCKED_PATHS` é a união do ambiente, da config padrão e do
destino. Nome desconhecido é erro; o CLI nunca cai em outro servidor.

## site.json

O `site.json` personaliza a home. Aponte `DUMPS_SITE` para ele e rode `dumps install-dumpsd`. O arquivo é gravado como `dumps-meta/.site.json` e a home é refeita. Para mudar os textos depois, edite o arquivo e rode `install-dumpsd` de novo: o `dumps regen` não reenvia o arquivo. Veja `examples/site.json`.

O arquivo precisa ser um objeto JSON. Campos desconhecidos são recusados. Todos os campos são opcionais.

| Campo | Padrão | Significado |
|-------|--------|-------------|
| `title` | host de `DUMPS_URL` | Título da página e marca |
| `description` | `Artifacts published with dumps.` | Meta description |
| `tagline_html` | `description`, com HTML escapado | Frase sob o título (HTML cru) |
| `host_card_html` | vazio | Bloco opcional perto do fim da home (HTML cru) |
| `footer_html` | vazio | Acrescentado ao rodapé da home, depois do link do host (HTML cru) |
| `featured` | vazio | Links em destaque no topo da home: `[{ "id": "...", "label": "...", "note": "..." }]` |
| `listing_dir` | `admin` | Pasta, dentro da raiz, onde a listagem privada é gravada |

Como o `featured` funciona:

- Cada id listado que tem um dump vira um bloco de link no topo da home, com o rótulo, o título do dump e a nota opcional. A busca cobre todos os manifests, inclusive os dumps arquivados.
- `label` vazio vira `Em destaque`. `note` é opcional. Os dois têm o HTML escapado.
- Um id sem dump correspondente é ignorado. Um id que não é um id de dump válido invalida o arquivo inteiro.

Como o `listing_dir` é validado:

- Precisa ser um caminho relativo dentro da raiz. Não pode ser absoluto, ser `.` nem começar com `..`.
- O primeiro componente, comparado sem diferenciar maiúsculas, não pode ser `dumps`, `dumps-meta`, `dumps-staging` nem `bin`, e não pode começar com ponto.
- Mantenha fora da pasta pública. Se mudar, mude também o `root` do bloco do admin no Caddyfile.

Como o arquivo é enviado: o `install-dumpsd` confere que é um objeto JSON, envia e renderiza. Se o `dumpsd` recusar (campo desconhecido, `listing_dir` inválido, id inválido em `featured`), o `site.json` anterior continua no lugar, ou nenhum, se não havia, e o CLI termina com saída 4 e a mensagem `site.json recusado pelo dumpsd; o anterior foi mantido`.

Aviso: `tagline_html`, `host_card_html` e `footer_html` entram na home como HTML cru e confiável. Não são sanitizados. Coloque só conteúdo que você escreveu.

## dumpsd

O `dumpsd` fica instalado em `$DUMPS_ROOT/bin/dumpsd`. Erros de uso saem com 1 e falhas saem com 4.

`render`, `apply`, `serve` e `activate` aceitam `--root <dir>`. Sem a flag, o `dumpsd` usa o diretório atual só se ele tiver `dumps-meta/`. Caso contrário, falha e pede para rodar dentro da raiz ou passar `--root`. O `prepare` trabalha na pasta de `--dir` e não tem `--root`.

### version e capabilities

```bash
bin/dumpsd version
```

```bash
bin/dumpsd capabilities
```

`capabilities` imprime `render serve apply prepare activate unprepare publish-https auth-jwt container-listener dump-owner-read publish-only guest-isolation mcp-publish apply-thumb`. O CLI usa isso para detectar um binário defasado no servidor: o `dumps publish` exige `prepare` e `activate`, e o `dumps pull` exige também `unprepare`. Os dois terminam com saída 4 e a dica de rodar `dumps install-dumpsd` quando falta um deles.

### render

```text
dumpsd render --base-url <url> [--ga] [--no-lock] [--root <dir>]
```

Refaz `dumps/index.html` e a listagem a partir dos manifests, sob o lock.

- `--base-url`: obrigatória.
- `--ga`: faz a home carregar o `dumps-bar.js`, para o GA4 cobrir a home também. Liga sozinha quando a barra instalada já contém o snippet do GA4.
- `--no-lock`: pula o lock. Para quem já o segura. Não use no dia a dia.

### prepare

```text
dumpsd prepare --dir <pasta> [--manifest <arquivo>]
```

Lê uma especificação JSON do stdin (até 64 KiB) e injeta barra, rodapé e tags Open Graph em cada arquivo HTML de `--dir`. Com `--manifest`, grava também o tamanho total no manifest. Todos os campos da especificação são obrigatórios e campos desconhecidos são recusados: `title`, `url`, `version`, `authors` (um array JSON codificado como string), `bar`, `footer`, `og_image`, `og_authors`. O CLI monta isso por você.

### activate

```text
dumpsd activate --base-url <url> [--ga] [--root <dir>] <id>
```

Ativa uma publicação preparada. Sob o lock, faz backup do conteúdo, do manifest, da barra e da miniatura atuais, troca `dumps-staging/<id>` por `dumps/<id>`, move manifest, barra e miniatura para o lugar e refaz a home e a listagem. Se qualquer passo falhar, restaura os backups e sai com 4. Precisa de `dumps-staging/<id>` e do manifest temporário `dumps-meta/.<id>.json.tmp`, senão falha com `staging incompleto`.

O CLI chama esse subcomando por ssh (ou localmente), então o servidor não precisa do comando `flock`: o lock é do próprio `dumpsd`, e isso funciona no macOS. Veja [architecture.md](architecture.md#fluxo-do-publish).

### unprepare

```text
dumpsd unprepare --dir <pasta> --url <url do dump>
```

Desfaz o `prepare` em cada arquivo HTML de `--dir`: remove as tags `<dumps-bar>` e `<dumps-footer>` com a tag de script delas, e a sequência de tags Open Graph e Twitter card que o `prepare` pôs logo depois do `<head>`. `--url` precisa ser `http(s)://host/caminho/` com a barra final, e `--dir` não pode ser um symlink. Só mexe no que carrega `--url` (a URL do dump gravada no manifest) e no formato exato que o `prepare` escreve, então tags escritas pelo autor ficam. A sequência injetada é reconhecida tag a tag, por valor: os valores fixos que o `prepare` escreve (tipo, nome do site, locale, URL da miniatura na mesma origem, card), o título repetido em `og:title`, `twitter:title` e `og:image:alt`, e a descrição repetida em `og:description` e `twitter:description`. A sequência sai quando tem o `og:url` do dump ou, quando o autor definiu o próprio `og:url`, o `og:type`, o `og:site_name` e o `og:locale` que o `prepare` escreve. Uma tag do autor colada logo depois da sequência fica, a menos que o valor seja exatamente o que o `prepare` teria escrito. Arquivos UTF-16 são pulados. É o passo que o `dumps pull` usa para recuperar o HTML como era antes do publish, porque o servidor guarda só o arquivo já injetado.

### apply

```text
dumpsd apply --base-url <url> [--root <dir>] <archive|unarchive|title|thumb|delete> <id>
```

Executa uma ação do admin pelo shell. `title` lê o novo título do stdin. Além de 0, 1 e 4, sai com 5 quando a mudança foi aplicada mas a home e a listagem não foram regeneradas (rode `dumps regen`), e com 6 quando o dump não existe. O `delete` também remove uma pasta órfã sem manifest.

### serve

```text
dumpsd serve --base-url <url> --origin <url> [--listen <addr> [--listen-any]] [--admin-listen <addr>] [--root <dir>] [--auth access|tailscale|jwt|none] [--team <host>] [--aud <tag>] [--allow <login|e-mail|@grupo>]... [--jwt-issuer <url>] [--jwt-audience <aud>] [--jwt-jwks-url <url https>] [--hd <domínio>] [--jwt-header <nome>] [--jwt-alg RS256|ES256] [--jwt-groups-claim <claim>] [--role-publisher <e-mail|@grupo>]... [--role-admin <e-mail|@grupo>]... [--static [--serve-dumps]]
```

Executa a API HTTP do admin.

| Flag | Padrão | Significado |
|------|--------|-------------|
| `--base-url` | obrigatória | URL pública |
| `--origin` | obrigatória | Origem exata aceita nos `POST`s: a origem da página do admin |
| `--listen` | `127.0.0.1:8090` | Precisa começar com `127.0.0.1:`, `localhost:` ou `[::1]:`, a menos que `--listen-any` esteja ligada |
| `--listen-any` | desligada | Permite `--listen` e `--admin-listen` fora do loopback (por exemplo `0.0.0.0:8090`). Só é aceita quando o `--auth` verifica identidade (`access` e `jwt`); com `none` ou `tailscale` é recusada na partida, até em endereço de loopback. Veja [container.md](container.md) |
| `--admin-listen` | vazio | Listener do admin, só loopback a menos que `--listen-any` esteja ligada. Obrigatória com `--static`, numa porta diferente de `--listen` |
| `--root` | diretório atual com `dumps-meta/` | Raiz dos dumps |
| `--auth` | `access` | `access` exige `--team` e `--aud`. `tailscale` aceita `--allow` repetida, opcional. `jwt` verifica um token OIDC ou IAP e exige as flags `--jwt-*` e `--hd`. `none` é para o modo local. Veja [auth.md](auth.md) |
| `--team` | vazio | Host do time no Access (obrigatório com `access`) |
| `--aud` | vazio | AUD do app no Access (obrigatório com `access`) |
| `--allow` | vazio | Login permitido com `tailscale`. Com `jwt`, um e-mail ou `@grupo` autorizado a ler. Repita a flag para vários |
| `--jwt-issuer` | vazio | `iss` exato do token (obrigatória com `jwt`) |
| `--jwt-audience` | vazio | Valor que o `aud` do token precisa conter (obrigatória com `jwt`) |
| `--jwt-jwks-url` | vazio | URL `https://` das chaves públicas (obrigatória com `jwt`) |
| `--hd` | vazio | Domínio do Google Workspace que a claim `hd` precisa igualar (obrigatória com `jwt`) |
| `--jwt-header` | `Authorization` | Header com o token. `Authorization` recebe `Bearer <token>`, outro nome recebe o token puro |
| `--jwt-alg` | `RS256` | `RS256` ou `ES256`, só um |
| `--jwt-groups-claim` | `groups` | Claim lida nas entradas `@grupo` |
| `--role-publisher` | vazio | E-mail ou `@grupo` autorizado a publicar com `jwt`. Repita a flag para vários |
| `--role-admin` | vazio | E-mail ou `@grupo` autorizado a usar a API do admin (e a publicar) com `jwt`. Repita a flag para vários |
| `--static` | desligada | Serve o site público e o admin por este processo. Só com `--auth none`, ou com `--auth jwt` mais `--serve-dumps`, e com `--admin-listen`. O `--auth none` é o que o `dumps serve-local` usa |
| `--serve-dumps` | desligada | Leitura por dono ou admin: os dois listeners identificam o chamador a cada leitura e o `dumps/` só é servido ao dono de cada dump ou a um admin. Exige `--static` e `--auth jwt`; `access`, `tailscale` e `none` são recusados. Grava `owner` no manifest na publicação por HTTPS. Veja [security.md](security.md) |

Sem `--static`, um listener serve a API em `/_dumps/api/*` e o `/healthz`, e qualquer outro caminho devolve 404. Em produção, quem serve os arquivos é o proxy.

Com `--static`, são dois listeners. O `--listen` serve só `dumps/`, e o `--admin-listen` serve a listagem em `/_dumps/` e a API. A API só aceita a origem do admin.

O `GET /healthz` responde `ok` sem login. Ele fica antes do portão de auth, aceita só `GET`, não devolve versão e nunca toca o `--root`, então serve para probes de liveness de contêiner. Ele não mostra que o volume está montado, e no `--static` sombreia um dump de id `healthz`. O `--admin-listen` sem `--static` é validado, mas ignorado.

#### Publicar por HTTPS

O `POST /_dumps/api/publish` fica desligado, a não ser que o `serve` suba com `--publish`. Ele é servido pelo listener da API (e pelo listener do admin com `--static`), nunca pelo público. As checagens seguem a mesma ordem das outras ações (login, `POST`, `Origin` exato), e só então o endpoint usa os próprios limites em vez do corpo JSON de 4 KiB.

| Flag | Padrão | Significado |
|------|--------|-------------|
| `--publish` | desligada | Liga o endpoint. Recusada na partida quando `--origin` tem a mesma origem que `--base-url` (compara as duas strings, esquema, host e porta; não enxerga dois nomes que chegam ao mesmo lugar por um proxy). `DUMPS_PUBLISH=on` na config do CLI a acrescenta ao serviço |
| `--publish-only` | desligada | Este processo responde só `POST /_dumps/api/publish` (e `/healthz`, e `/mcp` com `--mcp-aud`), trata toda identidade como publicador e deixa cada uma substituir só os próprios dumps. Um dump novo é arquivado, então fica fora da home até um admin desarquivar. A página roda numa origem isolada. Exige `--guest-authors`, `--publish` e um `--auth` com identidade (`access`, `tailscale` ou `jwt`), e é recusada com `--static`. Nenhuma chave do CLI a escreve. Veja [auth.md](auth.md#instância-só-de-publicação) |
| `--guest-authors` | vazio | Arquivo JSON da identidade para o nome do rodapé. Obrigatória com `--publish-only` e recusada sem ela. Veja [auth.md](auth.md#instância-só-de-publicação) |
| `--mcp-aud` | vazio | AUD da aplicação do Access que protege o `/mcp`. Liga a publicação por MCP neste processo. Exige `--publish-only` e `--auth access`, e precisa ser diferente de `--aud`. O HTML de uma chamada vai até 2 MiB, e o corpo dela até cerca de 5 MiB ou até `--publish-max-bytes` se ele for menor. Veja [auth.md](auth.md#publicar-por-mcp) |
| `--publish-max-bytes` | 67108864 (64 MiB) | Limite do corpo inteiro do upload (comprimido). Acima: `413` |
| `--publish-max-unpacked` | 268435456 (256 MiB) | Limite dos bytes descomprimidos. Acima: `413` |
| `--publish-max-files` | 5000 | Limite de arquivos e pastas no pacote. Acima: `413` |
| `--publish-timeout` | 5m | Tempo total de um publish. Cliente que fica 30 segundos sem enviar nada também é cortado (`408`) |

O pedido é `multipart/form-data` com estas partes, cada uma no máximo uma vez:

- `fields`: JSON, chave desconhecida é recusada. `title` (obrigatório), `kind` (`dir` ou `file`, obrigatório), `source_name` (obrigatório), `id`, `title_explicit`, `authors` (até 20 `{name, url}`, `url` opcional e `http(s)`), `bar`, `footer`, `hidden`, `source` (`cli` ou `agent`).
- `content`: o `tar.gz`. Precisa ter um `index.html` comum na raiz. Só arquivos comuns e pastas: symlink, hardlink, device, fifo, caminho absoluto, `..` e entradas chamadas `.DS_Store`, `.git` ou começando com `._` são recusados com `400`. Os modos são normalizados para `0644` e `0755`. Com `kind` `file`, o pacote só pode ter o `index.html`.
- `thumb`: JPEG opcional, até 2 MiB. Sem ele, um dump que já tem miniatura continua com ela e um novo ganha uma capa genérica.

O servidor nunca lê `version`, `url`, `bytes`, `created`, `updated`, `machine` nem `publisher` do pedido (enviar é `400`). Ele os deriva, junto do id quando `id` falta (10 caracteres de `a-z2-7`), e mescla `created`, `archived`, `title_locked` e `source` do manifest anterior do mesmo jeito que o `dumps publish`. Com `--publish-only`, um dump sem manifest anterior é arquivado, seja qual for o `hidden`. A versão da barra é o hash do arquivo da barra já instalado. `machine` é `https`. `publisher` é a identidade que o modo de login devolveu: o e-mail do token do Access, `service:<common_name>` num service token, ou o login do Tailscale. Pedido sem identidade utilizável é recusado com `403`.

A resposta é `{"ok":true,"id":"...","url":"...","bytes":N}`. `409` significa que a instância ainda não tem a barra. 

Status: `200` publicado, `400` pacote ou campos inválidos, `403` login, identidade ou `Origin` recusados, `404` `--publish` desligado, ou o id existe e não é seu (`--serve-dumps`, `--publish-only`), `405` não é `POST`, `408` upload lento demais ou acima do tempo total, `409` ainda sem barra instalada, `413` acima de um limite de tamanho, `415` não é `multipart/form-data`, `500` falha do servidor (também quando o response writer não aplica prazos por pedido, caso em que nada é publicado), `503` com `Retry-After: 5` quando já há quatro publicações em andamento.

O pacote é extraído fora do lock, numa pasta própria de cada pedido, e a troca para `dumps/<id>` roda numa única aquisição do lock: dois uploads do mesmo id se serializam e o último vence inteiro. O publish HTTPS usa nomes de staging próprios (`dumps-staging/.pub-<id>` e seus `.tmp`), então nunca mexe no staging de um publish ssh do mesmo id.

Sem `--serve-dumps` nem `--publish-only`, qualquer identidade que o modo de login aceite pode sobrescrever qualquer id existente: não há dono por dump, e o `publisher` passa a ser quem enviou por último.

## Makefile

| Alvo | O que faz |
|------|-----------|
| `make test` | `go test -race ./...` em `server/` |
| `make lint` | gofmt, `go vet` e shellcheck |
| `make build` | Compila o `dumpsd` para esta máquina em `bin/` |
| `make check` | `lint` e `test`, o mesmo do CI |
