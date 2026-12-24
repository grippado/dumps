# Autenticação do admin

Os dumps publicados são estáticos e não têm login próprio. Uma instalação pode servi-los publicamente ou restringir todo o host de artefatos com uma policy externa de SSO ou VPN. `DUMPS_AUTH` vale só para a API do admin: o `dumpsd serve` confere toda requisição sob `/_dumps/api/` com um de quatro modos, escolhido com `--auth` (ou `DUMPS_AUTH` na configuração do CLI). O padrão é `access`.

A página da listagem é HTML estático. Quem a protege é o login na frente do host do admin (Access, Tailscale), não o `dumpsd`. O host público não tem API. O `dumpsd serve` só escuta em loopback e recusa iniciar em outro endereço.

Para um serviço instalado, `DUMPS_AUTH` é `access`, `tailscale` ou `jwt`. O CLI recusa `DUMPS_AUTH=none` para serviço.

A checagem de identidade vem primeiro. Uma falha devolve `403 acesso negado`, e o motivo vai para o log.

## access (Cloudflare Access)

Configuração: `DUMPS_AUTH=access`, `DUMPS_ACCESS_TEAM`, `DUMPS_ACCESS_AUD`, `DUMPS_ADMIN_ORIGIN`. Guia: [exposure/cloudflare.md](exposure/cloudflare.md).

O `dumpsd` lê o header `Cf-Access-Jwt-Assertion` e o verifica por conta própria, então um pedido que não passou pelo Access não consegue forjá-lo. Qualquer problema nega o acesso.

O que é conferido:

- O token existe, tem no máximo 16 KiB e três partes separadas por ponto.
- O algoritmo do header é `RS256`. Qualquer outro (incluindo `none` e `HS256`) é recusado.
- A assinatura confere com a chave RSA do `kid` do token.
- `iss` é exatamente `https://<time>`.
- `aud` contém a tag AUD configurada (string ou lista).
- `exp` existe e não passou, e `nbf` (se houver) não está no futuro, os dois com 60 segundos de tolerância de relógio.

As chaves de assinatura vêm de `https://<time>/cdn-cgi/access/certs` e ficam em cache:

- As chaves são renovadas depois de uma hora, com pelo menos um minuto entre tentativas (10 segundos antes da primeira busca bem-sucedida).
- Se a renovação falhar, as chaves em cache continuam valendo por até 24 horas depois da última busca bem-sucedida. Depois disso, todo pedido é negado.
- Um `kid` desconhecido é negado.

A claim `email` (ou `common_name`, em service tokens que não têm e-mail) rotula linhas de log e é gravada como `publisher` no manifest de um dump publicado por HTTPS. Não é checagem de autorização: quem pode entrar é decidido pela policy do Access. Veja [exposure/cloudflare.md](exposure/cloudflare.md).

## tailscale

Configuração: `DUMPS_AUTH=tailscale` e, opcionalmente, `DUMPS_TAILSCALE_ALLOW` (logins separados por espaço, uma flag `--allow` para cada).

Usa a identidade que o `tailscale serve` coloca no header `Tailscale-User-Login`.

- O par TCP precisa ser loopback. Qualquer outro é negado.
- O header precisa existir e não estar vazio.
- Com um ou mais `--allow <login>` (`DUMPS_TAILSCALE_ALLOW`), o login precisa estar na lista (sem diferenciar maiúsculas). Sem lista, qualquer login que chegue ao listener é aceito.

Este modo confia num header comum. Só é seguro quando o `tailscale serve` é o único caminho até o listener do admin. O `dumpsd` aceita o header de qualquer conexão em loopback, então não ponha nenhum outro proxy ou túnel na frente que possa repassar um `Tailscale-User-Login` enviado pelo cliente, e nunca chegue a ele por Funnel ou por um hostname público. Veja [exposure/alternatives.md](exposure/alternatives.md).

## jwt (token OIDC ou IAP, Google Workspace)

Configuração: `DUMPS_AUTH=jwt` com as chaves abaixo, que o `install-dumpsd` grava no serviço como as flags do `dumpsd serve` da tabela. Você também pode rodar o `dumpsd serve --auth jwt` por conta própria (um arquivo de unit, um contêiner). Ele escuta em loopback por padrão; o `--listen-any` é aceito com este modo para um contêiner, veja [container.md](container.md). O CLI nunca passa `--listen-any` para um serviço que instala.

| Chave | Flag | Obrigatória |
|-------|------|-------------|
| `DUMPS_JWT_ISSUER` | `--jwt-issuer` | sim |
| `DUMPS_JWT_AUDIENCE` | `--jwt-audience` | sim |
| `DUMPS_JWT_JWKS_URL` | `--jwt-jwks-url` | sim, precisa ser `https://` |
| `DUMPS_HD` | `--hd` | sim, um domínio sem `@` |
| `DUMPS_JWT_HEADER` | `--jwt-header` | não, letras, números e `-` |
| `DUMPS_JWT_ALG` | `--jwt-alg` | não, `RS256` ou `ES256` |
| `DUMPS_JWT_GROUPS_CLAIM` | `--jwt-groups-claim` | não |
| `DUMPS_ROLE_PUBLISHER` | `--role-publisher`, uma por item | não |
| `DUMPS_ROLE_ADMIN` | `--role-admin`, uma por item | não |
| `DUMPS_JWT_ALLOW` | `--allow`, uma por item | não |

As três últimas são listas separadas por espaço, e cada item precisa ser um e-mail ou `@grupo` (a mesma regra que o `dumpsd` aplica). Essas três aceitam `+` (`ada+dumps@example.com`) além dos caracteres comuns; `%`, `$`, `&` e `<` continuam recusados. O `+` é seguro na unit do systemd, no plist do launchd e no script do runit que o CLI escreve. Uma chave obrigatória ausente, uma URL de JWKS que não seja `https`, um item de lista inválido ou um valor com caractere fora de `A-Z a-z 0-9 : / . _ @ -` faz o `install-dumpsd` terminar com saída 1 antes de trocar qualquer coisa, em vez de deixar um serviço reiniciando em loop. Chave opcional não definida não gera flag, e valem os padrões do `dumpsd`.

Como a unit precisa de um `dumpsd` que conheça o `--auth jwt`, o `install-dumpsd` confere se o binário novo lista `auth-jwt` em `dumpsd capabilities` antes de trocá-lo (saída 4 se não listar), e o `rollback-dumpsd` recusa voltar a um binário sem `auth-jwt` enquanto a unit instalada usar `--auth jwt`.

```text
dumpsd serve --base-url <url> --origin <url> --auth jwt \
  --jwt-issuer <issuer> --jwt-audience <aud> --jwt-jwks-url <url https> --hd <domínio> \
  [--jwt-header <nome>] [--jwt-alg RS256|ES256] [--jwt-groups-claim <claim>] \
  [--role-publisher <e-mail|@grupo>]... [--role-admin <e-mail|@grupo>]... [--allow <e-mail|@grupo>]...
```

| Flag | Padrão | Significado |
|------|--------|-------------|
| `--jwt-issuer` | obrigatória | `iss` exato do token |
| `--jwt-audience` | obrigatória | O `aud` do token (string ou lista) precisa conter este valor |
| `--jwt-jwks-url` | obrigatória | De onde vêm as chaves públicas. Precisa ser `https://`, e um redirect para qualquer coisa que não seja `https` é recusado |
| `--hd` | obrigatória | Domínio do Google Workspace. A claim `hd` precisa existir e ser igual a ele. Domínios não diferenciam maiúsculas: o valor da flag e a claim vão para minúsculas antes de comparar, e um valor vazio é recusado na inicialização |
| `--jwt-header` | `Authorization` | Header que carrega o token. `Authorization` recebe `Bearer <token>`. Qualquer outro nome (por exemplo `X-Goog-Iap-Jwt-Assertion`) recebe o token puro |
| `--jwt-alg` | `RS256` | O único algoritmo aceito: `RS256` ou `ES256`. Um valor só, então um token que declare o outro é recusado |
| `--jwt-groups-claim` | `groups` | Claim lida nas entradas `@grupo`. Uma string ou uma lista de strings |

As checagens são as mesmas do `access`, que nega por padrão (o mesmo código): token presente, com no máximo 16 KiB e três partes, o único algoritmo configurado (`none` e `HS256` são recusados), assinatura contra a chave do `kid` do token (chave RSA para `RS256`, chave P-256 para `ES256`; uma chave do outro tipo no conjunto é ignorada), `iss`, `aud`, `exp` obrigatório e `nbf` opcional com 60 segundos de tolerância. O cache de chaves também é o mesmo: renovação depois de uma hora, ao menos um minuto entre tentativas, chaves em cache valendo por até 24 horas depois da última busca bem-sucedida, `kid` desconhecido negado. Além disso, o `jwt` acrescenta:

- `hd` precisa existir e ser igual a `--hd`.
- `email_verified`, quando presente, precisa ser `true` (o booleano ou a string `"true"`). Ausente é aceito, porque tokens do IAP não o trazem.
- A claim `email` precisa existir. Ela vai para minúsculas e é a identidade que aparece no log e é gravada como `publisher` no manifest.

Um token sem a claim `hd` (conta fora do Google Workspace, inclusive alguns tokens do IAP) é recusado. Sem nenhum `--allow`, todas as contas do domínio `hd` podem ler.

Valores típicos, NÃO VERIFICADOS contra os provedores e a confirmar na documentação do Google antes de depender deles (inclui a assinatura `ES256` do IAP, seu `iss`, a URL do JWKS e o formato do `aud`, e a afirmação de que tokens do IAP não trazem `email_verified`). Login do Google: issuer `https://accounts.google.com`, JWKS `https://www.googleapis.com/oauth2/v3/certs`, `RS256`. Identity-Aware Proxy: issuer `https://cloud.google.com/iap`, JWKS `https://www.gstatic.com/iap/verify/public_key-jwk`, `ES256`, header `X-Goog-Iap-Jwt-Assertion`, audience `/projects/<número>/apps/<id>` (ou a forma do serviço de backend mostrada nas configurações do IAP).

### Papéis

`jwt` é o único modo com papéis. São três, e cada um inclui o anterior:

| Papel | Quem | O que pode |
|-------|------|------------|
| leitor | Quem passa nas checagens acima. Com `--allow`, só as pessoas e grupos listados | Autenticar. As chamadas da API exigem um papel maior |
| publicador | Listado em `--role-publisher` (ou admin) | `POST /_dumps/api/publish` |
| admin | Listado em `--role-admin` | `archive`, `unarchive`, `title`, `delete`, e também publicar |

Cada flag é repetível, e cada valor é um e-mail (`ada@example.com`, comparado em minúsculas) ou `@<grupo>`, que casa quando a claim de grupos (`--jwt-groups-claim`) contém `<grupo>` (comparado em minúsculas). Um valor que não seja nenhum dos dois é recusado na inicialização. Um e-mail em `--allow` ou numa lista de papel não precisa estar no domínio de `--hd`, mas o token precisa.

- Padrão: todo mundo que passa no `hd` lê, ninguém publica, ninguém administra. Publicar e a API do admin ficam abertos só a quem você listar.
- `--allow` estreita os leitores. Um publicador ou um admin não precisa estar nela.
- O papel é conferido depois do login, do método e do `Origin`. Quem não tem o papel recebe `403`, e o log diz qual papel faltou. O `404` de ação desconhecida e o `415` do endpoint de publicação só vêm depois da checagem de papel.
- `--jwt-issuer`, `--jwt-audience`, `--jwt-jwks-url`, `--hd`, `--jwt-header`, `--jwt-alg`, `--jwt-groups-claim`, `--role-publisher` e `--role-admin` são recusadas sempre que passadas, com qualquer outro `--auth`, para que uma lista de papéis nunca seja ignorada em silêncio.

Os outros modos não têm papéis: toda identidade que eles aceitam é admin e publicador, como antes. A exceção é o `--publish-only`, abaixo.

### Instância só de publicação

O `dumpsd serve --publish --publish-only` serve para deixar alguém publicar sem virar admin. Rode-o como um segundo processo sobre o mesmo `--root`, com porta própria, hostname próprio no `--origin` e login próprio (no `access`, uma aplicação separada do Access, portanto outro `--aud`). O seu processo principal continua como está.

```text
dumpsd serve --listen 127.0.0.1:8092 --base-url <url dos dumps> --origin <url de publicação> \
  --auth access --team <host> --aud <aud da aplicação de publicação> --publish --publish-only \
  --guest-authors <root>/guest-authors.json
```

- Só existem `POST /_dumps/api/publish` e `GET /healthz`, mais o `/mcp` quando há `--mcp-aud` ([abaixo](#publicar-por-mcp)). Qualquer outro caminho responde `404` antes do login, inclusive `archive`, `unarchive`, `title` e `delete`.
- Toda identidade é publicador, nunca admin, seja qual for o modo de login. Com `jwt`, o papel de publicador continua exigido.
- Um dump novo grava a identidade como `owner`. Publicar sobre um id existente só funciona para o dono; qualquer outra pessoa, ou um dump sem dono, recebe o mesmo `404` e nada muda.
- Um dump novo começa fora da home, com ou sem `--hidden`: o servidor o arquiva. Um admin o coloca na home com `dumps unarchive <id>` ou pela listagem do processo principal. Publicar de novo mantém o estado do dump, então um dump que já está na home continua nela, a menos que o convidado passe `--hidden`. Fora da home não é privado: quem tem o link consegue abrir o dump.
- `--guest-authors` é obrigatória. É um objeto JSON da identidade para o nome que aparece no rodapé, por exemplo `{"ana@example.com": "Ana Souza"}`, lido na subida. Uma identidade fora do arquivo recebe `403`. Os campos `authors`, `bar` e `footer` do envio são ignorados, e a identidade em si nunca entra na página. Guarde o arquivo fora de `dumps/`, com modo `0600`.
- O convidado envia um único `index.html` autocontido em UTF-8, de até 16 MiB. O servidor o grava como `dumps/<id>/dumps-guest.txt`, com a barra e o rodapé, e nunca como `.html`. Só o bloco `@guest` do `deploy/Caddyfile` serve esse arquivo como página, e o mesmo bloco define `Content-Security-Policy: sandbox`. Copie o bloco para o seu Caddyfile antes de subir este processo; sem ele a página é um `404`. Veja [security.md](security.md#publicar-para-um-convidado).
- Um service token é a identidade `service:<common_name>`. Trocar o token muda a identidade, e a nova não é dona dos dumps antigos.

Com o Cloudflare Access, prefira a conta da própria pessoa a um service token: uma aplicação do Access para o hostname de publicação com uma política Allow só para o e-mail dela. O convidado roda `cloudflared access login --quiet <url de publicação>` uma vez por sessão e define `DUMPS_HTTPS_LOGIN=cloudflared` ([configuration.md](configuration.md#publicar-por-https)). O hostname público dos dumps não precisa de login. Isso exige uma máquina com o CLI, o `cloudflared` e um navegador, como o Claude Code no computador do convidado. Uma sessão remota no claude.ai não tem nada disso; nela, use o MCP.

### Publicar por MCP

Com `--mcp-aud`, o processo só de publicação também responde em `/mcp`, um servidor [MCP](https://modelcontextprotocol.io) remoto com uma ferramenta, `publish_page`. O convidado adiciona `https://<host de publicação>/mcp` como conector no assistente dele, entra pelo Cloudflare Access e publica dali. Não precisa do CLI nem do `cloudflared` do lado do convidado.

```text
dumpsd serve ... --auth access --team <host> --aud <aud da aplicação de publicação> \
  --mcp-aud <aud da aplicação do /mcp> --publish --publish-only --guest-authors <root>/guest-authors.json
```

- O `/mcp` tem uma aplicação própria do Access, com Managed OAuth ([configuração](exposure/cloudflare.md#opcional-publicar-por-mcp)). O `dumpsd` confere cada caminho só contra o AUD dele, então um login da API é recusado no `/mcp` e vice-versa. Ele não sobe se os dois forem iguais.
- `--mcp-aud` exige `--publish-only` e `--auth access`. Os outros modos de login são recusados.
- `publish_page` recebe `title`, `html`, um `id` opcional e um `thumbnail_jpeg_base64` opcional. Qualquer outro argumento é erro. As regras desta seção valem sem mudança: o nome do autor vem do `--guest-authors`, o dono é a identidade do login, uma página nova começa fora da home, e um `id` só funciona se estiver livre ou já for seu. `title` troca o título da página, como o `--title` do CLI.
- A mesma identidade é dona das próprias páginas nos dois caminhos, então uma página publicada pelo CLI pode ser atualizada por MCP.
- `thumbnail_jpeg_base64` é a capa do card na home e da prévia do link: um JPEG 16:10 em base64, de 320x200 a 1920x1200, até 512 KiB. 640x400 com menos de 40 KB basta. O servidor decodifica, regrava sem metadados e nunca abre a página para gerar uma. Uma imagem inválida recusa a chamada inteira e nada muda. Sem o argumento, uma página nova ganha uma capa genérica desenhada pelo servidor (nenhuma se o HTML declarar o próprio `og:image`) e uma atualização mantém a que existe.
- Um cliente que ainda mostra a ferramenta antiga, sem esse argumento, pode declarar a capa no `<head>` do HTML: `<meta name="dumps-thumbnail" content="data:image/jpeg;base64,...">`. Valem as mesmas checagens, o argumento vence a tag, e só uma URI `data:` é aceita: o servidor nunca busca um endereço. A tag conta nos 2 MiB de HTML e fica na página.
- Para uma página só com a capa genérica, o dono do servidor pode pôr uma real com [`dumps thumb <id>`](local.md#miniaturas).
- Não há ferramenta para listar, ler, arquivar ou apagar.
- O assistente escreve o HTML inteiro como argumento da chamada, então o limite de saída dele costuma chegar antes. O servidor aceita aqui até 2 MiB de HTML, contra 16 MiB pelo CLI. Para uma página grande, use o CLI.
- As checagens rodam nesta ordem: login (`403`), `POST` (`405`), `Origin` (`403`), nome no `--guest-authors` (`403`), `Content-Type: application/json` (`415`), tamanho (`413`). Aqui o `Origin` pode faltar, porque os assistentes chamam a partir de um servidor; quando vem, precisa ser igual ao `--origin`.

## none

Configuração: não há chave a definir para serviço. O `dumps serve-local` inicia o `dumpsd` com `--auth none` por conta própria e não lê `DUMPS_AUTH`.

`none` aceita só conexões diretas do loopback e não define identidade (`local` nos logs). Também recusa, com o mesmo `403`, qualquer pedido que traga um destes headers, que proxies e túneis adicionam:

- `X-Forwarded-For`
- `Forwarded`
- `Cf-Connecting-Ip`
- `X-Real-Ip`
- `Cf-Access-Jwt-Assertion`

O CLI recusa `DUMPS_AUTH=none` para um serviço instalado. Há um único uso para este modo: o modo local, em que só você alcança a porta.

Não ponha o `none` atrás de proxy ou túnel. A checagem de headers pega proxies que adicionam esses headers, mas um proxy na mesma máquina que não adicione nenhum deles ainda conecta pelo loopback e passaria. Numa máquina compartilhada, qualquer usuário local consegue chamar a API diretamente.

`--static` (servir o site pelo próprio `dumpsd`) é permitido com `--auth none`, ou com `--auth jwt` junto de `--serve-dumps`; `access` e `tailscale` são recusados porque só o `jwt` carrega e-mail verificado e papéis. Exige `--admin-listen` numa porta loopback diferente. Com `--auth none`, o listener do admin também serve a página da listagem sem login. Com `--auth jwt --serve-dumps`, os dois listeners exigem token válido e a listagem mostra só os dumps que o chamador pode ler. Nos dois casos só o listener do admin tem a API. Veja [local.md](local.md).

## Checagens em toda requisição à API

Depois da autenticação, nesta ordem:

1. O método precisa ser `POST` (senão `405`, com `Allow: POST`).
2. O header `Origin` precisa ser igual a `--origin` (`DUMPS_ADMIN_ORIGIN`), caractere a caractere: esquema, host e porta (senão `403`). No modo local a origem é `DUMPS_ADMIN_ORIGIN` ou `http://localhost:<porta de DUMPS_ADMIN_LISTEN>`, então abra o admin por `localhost`, não por `127.0.0.1`. Isso bloqueia requisições cross-site de um navegador logado. Um pedido sem `Origin` é recusado.
3. `Content-Type` precisa ser `application/json` (senão `415`).
4. O corpo tem no máximo 4 KiB e precisa ser um objeto JSON só com os campos `id` e `title`. Campos desconhecidos são recusados (`400`).
5. O `id` precisa casar com `^[a-z0-9][a-z0-9-]{0,62}$` (senão `400`).
6. As ações são `archive`, `unarchive`, `title` e `delete`. Outras devolvem `404`.
7. Em `title`, o valor é aparado e as sequências de espaços viram um só, precisa ser UTF-8 válido sem caracteres de controle nem de formatação invisíveis, e ter de 1 a 200 caracteres (senão `400`).

A checagem de `Origin` e o tipo JSON impedem que uma página de terceiros dispare ações com o seu login (CSRF). Um `POST` simples de formulário não passa.

Todas as respostas levam `Cache-Control: no-store` e `X-Content-Type-Options: nosniff`.

## Pôr outro login na frente

O modo `jwt` cobre um proxy ou provedor que envie um token OIDC ou IAP assinado para um domínio do Google Workspace. Não há modo embutido para outros proxies com identidade, como oauth2-proxy ou basic auth. Pôr um na frente do host do admin não faz o `dumpsd` verificá-lo, e `--auth none` não é uma forma segura de combinar os dois (veja acima). Isso ainda não tem suporte nativo. Use `access`, `tailscale` ou `jwt`, ou gerencie os dumps pelo CLI por ssh (`dumps archive`, `edit`, `rm`), que não precisa de host do admin.

Uma forma segura de acrescentar outro provedor é um modo no `dumpsd` que valide a identidade dentro do próprio binário, como o `jwt` faz.
