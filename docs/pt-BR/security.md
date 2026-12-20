# Segurança

O dumps é um publicador auto-hospedado de HTML estático. O listener de artefatos não tem login próprio, então você decide se vai servi-lo publicamente ou restringi-lo por uma camada externa de SSO/VPN. Esta página descreve o que ele defende, o que não defende e o que você precisa fazer por conta própria. Para reportar um problema, veja o [SECURITY.md](../../SECURITY.md).

## Modelo

- **O host de artefatos serve apenas arquivos estáticos de `dumps/`, sem login próprio.** Manifests (`dumps-meta/`), staging, `bin/` e a listagem ficam fora da pasta servida. O Caddy de exemplo esconde arquivos com ponto no início e redireciona as URLs `index.html` e `.html` para as limpas. No modo local, o `dumpsd --static` aplica as mesmas regras: segmentos com ponto no início devolvem 404, `/_dumps` devolve 404 na origem dos dumps, e só `dumps/` é servido ali. A origem dos artefatos é pública, a menos que uma policy externa de SSO ou VPN proteja o host inteiro.
- **Leitura por dono ou admin (opcional, `--static --auth jwt --serve-dumps`).** O próprio `dumpsd` serve o `dumps/` e identifica o chamador em toda rota de leitura: dumps, home, listagem, miniaturas e assets compartilhados. Um dump é legível pelo dono (o campo `owner` do manifest, o e-mail em minúsculas de quem publicou primeiro por HTTPS, herdado na republicação) ou por um admin. Um manifest sem `owner` (legado, ou publicado por SSH, que não grava dono), malformado, com mais de um objeto ou com `id` diferente do nome do arquivo só é legível por um admin. Uma leitura negada devolve o mesmo 404 de um id inexistente, sem `Last-Modified`, `ETag` nem 304, e toda resposta de leitura leva `Cache-Control: no-store`. O 403 fica só para falha de autenticação. Home e listagem são renderizadas a cada requisição com os manifests que o chamador pode ver. Sobrescrever um id existente por HTTPS exige o dono ou um admin; qualquer outro recebe 404. Symlinks sob `dumps/` nunca são seguidos. Ainda não existe (fatias seguintes): compartilhar com pessoas ou grupos, grupos no principal e edição de quem pode ler. Limite conhecido: todos os dumps seguem numa só origem, então o JavaScript de um dump que um admin abre roda com a sessão do admin e pode buscar todos os outros dumps. Com a flag desligada, nada muda.
  - Ids explícitos revelam existência: publicar sobre um id existente que não é seu devolve 404 `{"error":"não encontrado"}`, enquanto um id livre funciona, e o tempo também difere. Um publicador também pode reservar um id livre. A leitura segue negada nos dois casos.
  - Migração: o dono só é gravado enquanto `--serve-dumps` ou `--publish-only` está ligada. Dumps publicados antes disso, ou por SSH, não têm dono e são só de admin. Republicar (HTTPS ou SSH) sobre um dump que tem dono o mantém, mesmo com a flag desligada, então desligar e religar a flag não perde donos.
  - Existe uma janela pequena e conhecida entre a checagem de permissão e o envio do arquivo: o próprio `dumpsd` pode ter um admin apagando um dump e outro publicador reusando o id nesse intervalo. Ela não é fechada nesta fatia.
  - Um `GET /healthz` exato responde antes da autenticação e sombreia a raiz de um dump com id `healthz`; `/healthz/` e os demais caminhos ainda chegam ao dump.
  - Regra de login inalterada: token sem `email_verified` passa, `email_verified: false` é rejeitado, e a posse depende desse e-mail.
- **O host do admin fica atrás de login.** A página da listagem e `/_dumps/api/*` só devem ser alcançáveis por Cloudflare Access ou Tailscale. O `dumpsd` também verifica a identidade por conta própria (JWT ou header do Tailscale; `--auth jwt` ainda exige um `hd` do Workspace e os papéis de leitor, publicador e admin), o `Origin` e o formato do pedido. Veja [auth.md](auth.md).
- **O `dumpsd serve` escuta em loopback por padrão.** Ele recusa qualquer outro endereço em `--listen` ou `--admin-listen`. Nada abre uma porta de entrada na internet; quem expõe é o túnel. O único jeito de passar disso é o `--listen-any`, um opt-in explícito para contêineres que só é aceito com um modo de auth que verifica identidade (`access` e `jwt`) e é recusado com `none` e `tailscale`, que confiam em qualquer pedido vindo do loopback. O padrão recomendado para contêiner mantém o bind em loopback e põe um proxy no mesmo pod. Veja [container.md](container.md).
- **O `GET /healthz` fica fora do portão de auth.** Ele responde `200 ok` a quem alcançar o listener, não traz versão, dump nem caminho, aceita só `GET` e nunca lê o `--root`. É só um sinal de liveness e não diz nada sobre o volume.
- **Um único escritor.** Home, listagem e manifests são gravados só pelo `dumpsd`, sob um lock de arquivo, com gravação seguida de rename. A publicação envia para o staging e troca de forma atômica, com rollback.
- **O modo local tem duas origens.** Os dumps são servidos numa porta e o admin noutra. A API só aceita a origem do admin, então o JavaScript de um dump não consegue chamá-la. Veja [local.md](local.md).

## Regras de caminho e de id

- Ids casam com `^[a-z0-9][a-z0-9-]{0,62}$`, conferido no CLI, no `dumpsd activate`, no `dumpsd apply` e na API. Assim um id não tem `/`, `..` nem ponto no início, e `_` (a pasta dos arquivos compartilhados) não pode ser um id.
- O CLI recusa origens dentro de `DUMPS_BLOCKED_PATHS`, ou que as contenham (saída 2). Use para pastas que nunca devem ser publicadas, como as de trabalho ou de clientes. Cada item expande o `~` por conta própria.
- Em pastas, symlinks precisam resolver para dentro da pasta e não para um caminho bloqueado. O conteúdo é copiado com os symlinks resolvidos, e `.git/` e `.DS_Store` ficam de fora. Um arquivo solto precisa ser `.html` ou `.htm`.
- O `listing_dir` do `site.json` não pode ser absoluto, ser `.` nem começar com `..`. O primeiro componente não pode ser `dumps`, `dumps-meta`, `dumps-staging` nem `bin` (comparado sem diferenciar maiúsculas), e não pode começar com ponto.
- `DUMPS_ROOT` não pode conter aspa simples. Os valores gravados num serviço (a raiz resolvida, o endereço de escuta, a URL, a origem do admin, o time e o AUD do Access e cada login do Tailscale) só podem ter letras, números e `: / . _ @ -`, porque passam por um shell.

## O que um atacante consegue e não consegue

| Atacante | Consegue | Não consegue |
|----------|----------|--------------|
| Qualquer pessoa que alcance um host de artefatos sem proteção | Ler os dumps publicados e a home. Adivinhar ids (ids aleatórios de 10 caracteres não são adivinháveis na prática, mas um link deixa de ser segredo depois de compartilhado) | Ler manifests, staging ou a listagem, chamar a API do admin, gravar arquivos |
| Uma página visitada por um admin (CSRF) | Enviar um pedido cross-site ao host do admin | Passar pela checagem de `Origin` nem carregar um token válido do Access |
| Quem chega à API do admin sem login | Nada: `403` | Arquivar, renomear nem apagar |
| Quem forja um JWT | Nada | Assinar com a chave da Cloudflare. `alg: none` e `HS256` são recusados |
| Um token de outro app do Access, do mesmo time | Nada | Passar na checagem de `aud` |
| Com `--auth jwt`: um token válido de outro domínio do Google, um e-mail não verificado ou um token assinado com o outro algoritmo | Nada | Passar nas checagens de `hd`, `email_verified` e `alg` |
| Com `--auth jwt`: um usuário que passa no `hd` mas não está listado como publicador nem admin | Autenticar como leitor | Publicar (`403`) nem chamar as ações do admin (`403`) |
| Um token expirado, ou de outro time | Nada | Passar nas checagens de `exp` e `iss` |
| Um usuário logado e permitido pela sua policy (com `--auth jwt`, um listado como admin; um publicador só publica) | Arquivar, desarquivar, renomear e apagar qualquer dump. Com `serve --publish` ligado, também publicar ou substituir qualquer dump | Publicar nem alterar conteúdo enquanto `--publish` está desligado (isso exige ssh no servidor), nem executar comandos |
| JavaScript dentro de um dump, no modo local | Ler os outros dumps da origem dos dumps | Chamar a API do admin (o `Origin` dele não é o da origem do admin, e o listener dos dumps não tem API) |
| Um usuário ssh com a sua chave | Tudo | |

Dumps arquivados somem da home, mas podem ser lidos por qualquer pessoa que alcance o host de artefatos e tenha o link. `--hidden` serve para revisão, não para privacidade; o link fica no ar assim que a publicação termina. Use uma barreira externa de SSO ou VPN para material interno e `dumps rm` para tirar um dump do ar.

## Publicar por HTTPS

O `POST /_dumps/api/publish` permite que um login publique sem ssh, por isso fica **desligado por padrão**: a linha acima ("não publica") só vale enquanto o `serve --publish` está desligado. Ligue apenas para logins em quem você confiaria com ssh no servidor, porque quem publica pode substituir qualquer dump pelo id e gravar qualquer HTML que a origem dos dumps vai servir.

| Ameaça | O que impede |
|--------|--------------|
| O JavaScript de um dump chama o endpoint com a sessão do admin | O `serve` recusa subir com `--publish` quando `--origin` tem a mesma origem (esquema, host e porta) que `--base-url`, e a checagem exata de `Origin` vale como em toda ação. Ponha o admin noutro hostname |
| O listener público expõe o endpoint | O endpoint existe só nos listeners da API e do admin, nunca no público |
| Um caminho escapa do pacote (`../`, caminho absoluto, symlink, hardlink) | A extração aceita só arquivos comuns e pastas, recusa `..` e nomes absolutos, cria arquivos com `O_EXCL` numa pasta nova de cada pedido e nunca segue nem cria links |
| Uma bomba de descompressão ou uma enxurrada de entradas | Tetos no corpo comprimido, nos bytes descomprimidos, no número de entradas e no tempo total, mais um timeout de ociosidade e no máximo quatro publicações ao mesmo tempo |
| A barra é trocada por uma credencial de publicação | A barra nunca vem do pedido. O publish usa a barra instalada, e um `<id>.bar.tmp` antigo é removido antes da troca. Instância nova sem barra responde `409` |
| O cliente forja `url`, `version`, `bytes`, `created`, `machine` ou `publisher` | Não são aceitos: chave desconhecida em `fields` é `400`, e o servidor os deriva |
| Uma publicação sem autor | A identidade que o modo de login devolveu é gravada como `publisher` no manifest; identidade vazia é recusada com `403`. Em service tokens do Access o e-mail vem vazio, então usa-se `service:<common_name>` |
| O `tar` do macOS acrescenta `._*` (AppleDouble) ou `.DS_Store` | O servidor recusa com uma dica, e o CLI os deixa de fora (`COPYFILE_DISABLE=1`) |
| A sessão do Access vaza | Com `DUMPS_HTTPS_LOGIN=cloudflared` o token vai do `cloudflared` para um arquivo `0600` numa pasta temporária, removida no fim. Ele nunca é impresso nem passado como argumento |
| O arquivo de credencial vaza | Só o `curl` o lê, por um caminho em `DUMPS_HTTPS_HEADERS_FILE`; o CLI recusa se o modo não for `0600`, e o valor nunca aparece nos argumentos nem no `dumps config` |

Três limites a conhecer. Sem `--serve-dumps` nem `--publish-only`, qualquer identidade que o modo de login aceite pode sobrescrever qualquer id existente, e o `publisher` passa a nomear quem enviou por último. A única defesa de CSRF deste endpoint é a checagem exata de `Origin` (mais o login), e a recusa na partida compara só as strings de `--origin` e `--base-url`, então não detecta dois nomes que chegam à mesma origem por um proxy. Service tokens são gravados como `service:<common_name>`, e um pedido sem identidade é recusado. `DUMPS_PUBLISH=on` mantém a flag quando o `install-dumpsd` reescreve o serviço; deixe desligado onde a política é publicar só por ssh.

Quem publica tem a confiança do conteúdo do dump: a barra e o rodapé injetados não são fronteira de segurança ([abaixo](#html-de-terceiros-divide-a-sua-origem)). Tokens por pessoa e autorização mais fina ficam para trabalhos seguintes; este endpoint reaproveita o modo de login e registra quem publicou.

### Publicar para um convidado

O `--publish-only` ([auth.md](auth.md#instância-só-de-publicação)) tira as ações de admin e a substituição de dumps alheios. As páginas de convidado rodam o próprio JavaScript numa origem opaca, separada dos seus dumps:

- A resposta leva `Content-Security-Policy: sandbox allow-scripts ...` sem `allow-same-origin`. Scripts, bibliotecas de CDN, formulários, downloads e popups funcionam, mas a página não lê cookies, storage nem o HTML de outros dumps, e não registra service worker. O servidor põe `localStorage`, `sessionStorage` e `document.cookie` em memória antes do código do convidado, então páginas que os usam rodam, mas nada sobrevive a uma recarga. IndexedDB não está disponível, e um `fetch` envia `Origin: null`.
- O cabeçalho e o tipo `text/html` saem do mesmo bloco do Caddy, e o arquivo em disco é `.txt`. Pedir `dumps-guest.txt` direto dá `404`, e um caminho que escape dos dois blocos recebe texto puro, nunca uma página. Um proxy ou CDN na frente precisa manter o cabeçalho e respeitar o `Cache-Control: no-store`. Se você serve `dumps/` com outra coisa que não o `deploy/Caddyfile`, não mapeie `dumps-guest.txt` para HTML sem o mesmo cabeçalho.
- O nome do rodapé vem de `--guest-authors`, nunca do envio. A barra e o rodapé continuam no documento do convidado, então o CSS ou o JavaScript dele pode movê-los, escondê-los ou imitá-los, e a página pode navegar para outro lugar, como qualquer página web. Trate o rodapé como atribuição, não como prova.
- A página entra no ar na hora. Um dump novo enviado por esta instância fica fora da home até um admin desarquivar (um publish por ssh não segue essa regra), mas isso não é controle de acesso: quem tem o link consegue abrir.
- O isolamento começa com um binário que lista `guest-isolation` no `dumpsd capabilities`. Dumps de convidado publicados por um `--publish-only` antigo são `index.html` comuns, sem isolamento: peça ao convidado para publicar de novo ou apague-os. Para voltar atrás, pare o processo só de publicação. Não o rode com um binário mais antigo.
- Só o Caddy com o bloco `@guest` serve páginas de convidado. Com `dumpsd --static` ou `--serve-dumps` a página dá `404`, e o `--static` devolve o arquivo bruto como texto puro.
- O `dumps pull` recusa uma página de convidado, porque ela não tem `index.html`.
- O convidado pode reservar qualquer id livre. Publicar sobre ele por ssh mantém o convidado como dono, então ele pode substituir essa página depois. Apague o dump antes se quiser o id de volta.
- O `404` num id ocupado revela que o id existe.
- Com `--mcp-aud`, o assistente do convidado também publica ([auth.md](auth.md#publicar-por-mcp)). Um texto que o assistente leia pode tentar fazê-lo publicar algo que o convidado não pediu, e uma página publicada é pública na hora. A ferramenta é marcada como escrita que pode sobrescrever, então os clientes podem perguntar antes de cada chamada; mantenha essa confirmação ligada. Ela só alcança ids novos e as páginas do próprio convidado.
- O `/mcp` aceita um pedido sem `Origin`. O tipo de conteúdo JSON e a recusa de qualquer outro `Origin` impedem que uma página de terceiros o chame com o login do convidado.
- Não há cota por identidade, só os limites `--publish-max-*` por envio.
- O convidado não arquiva, não renomeia e não apaga, nem os próprios dumps. Um dump que você arquivou continua arquivado quando ele publica de novo. Um dump que você colocou na home continua na home, então um envio posterior do convidado aparece nela sem nova revisão.

## HTML de terceiros divide a sua origem

Fora as páginas de convidado acima, todo dump é servido da mesma origem, por exemplo `https://dumps.example.com`. Scripts de um dump conseguem ler os cookies e o `localStorage` de todos os outros dumps daquele host (a home guarda a preferência de visualização em `localStorage`, por exemplo) e buscar os arquivos deles. A barra injetada também grava ali um cookie pequeno, `dumps_tip`. Um dump malicioso também consegue se passar por uma página sua (a barra e o rodapé são HTML injetado, não uma fronteira de segurança), e uma má reputação pode alcançar o domínio inteiro.

O admin fica em outro hostname e a API exige um `Origin` exato, então um dump malicioso não consegue acionar o admin por si só. Mesmo assim, se o hostname do admin for um subdomínio do mesmo domínio registrável dos dumps, cookies definidos no domínio pai podem interferir.

Publique só HTML que você escreveu ou em que confia. Para conteúdo em que você não confia (gerado por outros, de origem desconhecida), use um domínio registrável separado e uma instância separada do `dumps`, com a própria raiz. O mesmo cuidado vale para páginas geradas por um agente.

No modo local, os dumps e o admin ficam em origens diferentes (portas diferentes), e a API só aceita a origem do admin. O JavaScript de um dump não consegue arquivar, renomear nem apagar outros dumps. Duas coisas continuam valendo:

- Os dumps ainda dividem a origem dos dumps entre si, como acima.
- `--auth none` confia em qualquer pedido direto do loopback. Ele recusa pedidos que tragam `X-Forwarded-For`, `Forwarded`, `Cf-Connecting-Ip`, `X-Real-Ip` ou `Cf-Access-Jwt-Assertion`, mas um processo local que não seja um navegador pode definir o `Origin` sozinho e chamar a API. Trate o modo local como de um usuário só.

## HTML confiável no site.json

`tagline_html`, `host_card_html` e `footer_html` do `site.json` entram na home como HTML cru ([configuration.md](configuration.md)). Trate o `site.json` como código: só o dono do servidor deve poder editá-lo.

## Segredos e arquivos que nunca entram em commit

- As credenciais do túnel (`~/.cloudflared/<TUNNEL-UUID>.json`) e o `cert.pem` do `cloudflared tunnel login`.
- Chaves privadas de ssh.
- O seu `~/.config/dumps/config` real e qualquer `site.json` com texto privado. A tag AUD do Access não é um segredo, já que o JWT ainda precisa de uma assinatura válida. Mesmo assim ela identifica a sua instalação, junto com o domínio do time e os hostnames do admin, então mantenha a configuração privada também.

Faça commit só de `examples/`, com hostnames `example.com`.

## Notas de privacidade

- Com `DUMPS_GA_ID` definido, cada dump e a home carregam `googletagmanager.com` e reportam visualizações de página e os eventos `share` e `dumps_clean_mode`. Deixe vazio para desligar. O ID do GA4 (`G-...`) aparece em claro no HTML servido.
- O analytics começa com o Consent Mode do Google em negado: nenhum cookie de analytics é gravado até o visitante clicar em Aceitar num banner pequeno (em inglês ou português, seguindo o idioma da página). A escolha fica no `localStorage` (`dumps-consent`) e o banner não volta naquele navegador. Recusar mantém os cookies desligados; o Google ainda pode receber pings sem cookie para modelagem.
- As tags Open Graph incluem a URL do dump e, quando existirem, os nomes dos autores.
- Os botões de compartilhar abrem links de compartilhamento do WhatsApp e do Telegram ao clicar. Nada é enviado antes disso.

## Boas práticas

- Crie o app do Access antes do registro DNS do admin.
- Nunca aponte o hostname público para o listener do admin.
- Rode `curl -i` no host do admin sem login e confira que ele não devolve a listagem.
- Reinstale o `dumpsd` ao atualizar o repositório (`dumps install-dumpsd`). O CLI avisa quando a versão do servidor está defasada.

## Reportar uma vulnerabilidade

Siga o [SECURITY.md](../../SECURITY.md). Não abra issue pública para falhas de segurança.
