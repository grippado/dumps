# Threat model: piloto de uma organização em Kubernetes

**Status:** proposta. Nada aqui está implementado. Esta página é o threat model curto que vem antes do trabalho de preparação, para que cada mudança aponte para uma decisão e não para uma opinião.

Ela cobre um único formato de implantação: uma organização roda o dumps na própria plataforma Kubernetes, leitores e publicadores entram com as contas Google Workspace da organização, e o `dump-this` publica por padrão na instância interna. Parte de [security.md](security.md), [auth.md](auth.md), [enterprise.md](enterprise.md) e da [proposta de roadmap](enterprise-roadmap.md). Hostnames, tenants, nomes de grupo e políticas da organização ficam em configuração privada, nunca neste repositório.

## O que muda em relação a hoje

| Hoje | No piloto |
|------|-----------|
| Publicar é ssh e rsync para um host | Um pod não tem ssh. Publicar exige um caminho HTTPS autenticado |
| O `dumpsd` checa identidade com Cloudflare Access, Tailscale ou, desde a fatia 2, um token OIDC ou IAP assinado (`--auth jwt`, com `hd` e papéis) | A identidade vem do ingress da plataforma e do Google Workspace |
| `dumpsd serve` recusa qualquer `--listen` fora do loopback, a menos que `--listen-any` esteja ligada, e a flag só é aceita com um modo de auth que verifica identidade | Um ingress e as probes do kubelet não alcançam o loopback do pod, o que o padrão sidecar ou o `--listen-any` resolve ([container.md](container.md)) |
| O estado é um diretório com `flock` | Um volume persistente, um único escritor |
| Leitores são públicos, a menos que exista um portão antes | Toda rota, leitores incluídos, precisa ficar atrás do portão |
| O proxy serve os arquivos e o `dumpsd serve` responde só `/_dumps/api/*` e `/healthz` | Um pod precisa de um processo que sirva `dumps/` também. O `--static` existe e, com `--auth jwt --serve-dumps`, serve o `dumps/` com leitura por dono ou admin (fatia 1 do trabalho de acesso por dump); sem essa flag, só vale com `--auth none`. A seção 7 propõe que o build enterprise sirva os artefatos por conta própria, o que se afasta de [security.md](security.md) e [architecture.md](architecture.md); essas páginas precisam ser atualizadas quando isso chegar |

## Ativos

1. O HTML publicado, que pode ser material interno.
2. O direito de publicar, sobrescrever e apagar dumps.
3. A identidade de quem publicou o quê.
4. A integridade da home, da listagem e dos manifests (um escritor, trocas atômicas).

## Ameaças e decisões por superfície

### 1. Leitura dos dumps e da home

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| Uma rota chega ao `dumpsd` sem passar pelo portão (segundo ingress, `NodePort`, um `Service` exposto por engano) | Uma regra de ingress cobre todo o host de artefatos. Uma `NetworkPolicy` deixa só o controlador de ingress alcançar o pod. Testar com `curl` sem login em cada host e esperar redirecionamento ao login ou `401` | Obrigatório |
| Uma conta Google de fora da organização entra | O portão restringe pelo claim de domínio hospedado verificado (`hd`), nunca pelo sufixo do e-mail | Obrigatório |
| `--hidden` é lido como privacidade | Manter a regra atual: `--hidden` não é fronteira. O portão é | Documentar |
| Leitores de um time leem os dumps de outro | O SSO não resolve: todos os dumps dividem uma origem ([security.md](security.md)). Com `--serve-dumps`, só o dono e os admins leem um dump, então um leitor de outro time deixa de vê-lo; compartilhamento e grupos ainda não existem. Sem a flag, uma instância por grupo de confiança | Mitigado com `--serve-dumps`; sem ela, aceitar no piloto, um grupo de confiança. A seção 7 (acesso por dump a cada leitura) substitui esta linha quando existir |

### 2. API admin (`/_dumps/api/*`)

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| Qualquer pod do cluster chama a API e define o `Origin` sozinho | `NetworkPolicy` para que só o ingress alcance o pod, mais o `dumpsd` verificando o chamador por conta própria, sem confiar na rede | Obrigatório |
| O `dumpsd` só verifica token assinado no modo Cloudflare Access, então atrás de outro portão não verificaria nada | Modo de auth novo que verifica um JWT assinado no estilo OIDC ou IAP: assinatura, `iss`, `aud`, `exp`, `nbf` e `hd` para Workspace. Falhar fechado, como o modo Access | Obrigatório, modo novo |
| Qualquer funcionário logado arquiva ou apaga qualquer dump | Papéis separados: leitor, publicador, admin. Autorização por grupo ou allowlist, porque um login Google bem-sucedido não é autorização | Obrigatório |

### 3. Caminho de publicação sem ssh

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| Um shell no pod ou `kubectl cp` vira a rota de publicação | Não usar. Criar um endpoint de publicação no `dumpsd` que recebe um bundle por HTTPS e roda o mesmo código de `prepare` e `activate` | Obrigatório |
| Credencial compartilhada de longa duração vaza da configuração do agente | Preferir token de curta duração ligado à identidade Google da pessoa. Credencial de serviço só para automação, com escopo de publicação, rotacionada, nunca em repositório | Obrigatório |
| Bundle grande demais ou malformado, path traversal | Reaproveitar as regras de id do `activate` e reconstruir no `dumpsd` as checagens de pasta que hoje só existem no CLI bash (symlinks que resolvem dentro da pasta, caminhos bloqueados, exclusões de `.git` e `.DS_Store`), porque um endpoint de bundle contorna o CLI. Adicionar teto de tamanho e timeout de requisição. Rejeitar qualquer coisa fora da pasta do id | Obrigatório |
| Ninguém sabe quem publicou | Gravar o publicador autenticado no manifest e registrar em log cada publicação e exclusão | Obrigatório |
| Um publicador sobrescreve o dump de outra pessoa | Decidir a posse: só o publicador original ou um admin pode republicar um id | Em aberto |

### 4. O HTML do próprio dump (não confiável)

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| O JavaScript de um dump roda com a sessão do portão do leitor na mesma origem, então pode buscar outros dumps | Aceito hoje para autores confiáveis ([security.md](security.md)). Publicar só HTML que você escreveu ou em que confia | Aceitar, documentar |
| O mesmo script chama a API de publicação ou admin com essa sessão | Servir a API em origem diferente da dos dumps, como o modo local já faz. Autenticar com bearer token, não cookie, e manter a checagem exata de `Origin` | Obrigatório |
| Requisições de terceiros e analytics vindos de um dump ou da barra | Manter `DUMPS_GA_ID` vazio e revisar fontes e scripts externos na política da própria organização | Obrigatório |

### 5. Armazenamento e execução

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| Duas réplicas, ou um rolling update sobreposto, colocam dois escritores no mesmo volume | Uma réplica, estratégia de atualização `Recreate`, volume `ReadWriteOnce`. O `flock` protege um nó, não um sistema de arquivos de rede compartilhado | Obrigatório |
| Perda do volume | Snapshots agendados do volume e teste de restauração. Fora de escopo: backend S3 | Obrigatório |
| O bind só em loopback bloqueia o ingress e as probes | Escolher um: um proxy sidecar no pod que escuta no IP do pod e encaminha ao loopback (todo pedido chega então como loopback, e os modos `none` e `tailscale` aceitariam qualquer coisa que o sidecar encaminhe: só vale com um modo de auth que verifica identidade), ou uma flag explícita de opt-in para bind fora do loopback, válida só com um modo de auth que verifica identidade | Decidido: o sidecar é o padrão recomendado e o `--listen-any` é o opt-in, os dois descritos em [container.md](container.md) |
| A imagem do contêiner carrega mais que o necessário | Construir de um release com tag, fixar por digest, rodar como não-root com sistema de arquivos raiz somente leitura, gravável só no volume. O `dumpsd` usa só a stdlib e `CGO_ENABLED=0` | Obrigatório |

### 6. O agente `dump-this`

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| Material interno vai para um destino público ou pessoal | O perfil enterprise aponta por padrão para a instância interna. Os fallbacks (a conta Claude logada, o ChatGPT Sites no Codex) só valem quando a audiência é verificada como privada à organização, como o [enterprise.md](enterprise.md) já diz | Obrigatório |
| O agente publica com conta pessoal numa máquina corporativa | A skill usa a conta já logada e nunca troca de conta | Manter |
| Destino, token ou política commitados num repositório | Mantê-los numa configuração gerenciada privada ou num overlay de plugin | Obrigatório |

### 7. Contas, acesso por dump e dados de uso

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| Um dump é lido por quem não foi autorizado | No build enterprise o `dumpsd` serve os artefatos e confere o chamador contra a lista de acesso do dump a cada leitura. A lista vive no manifest. Um dump novo é privado ao dono e pode ser aberto a pessoas, grupos do Google Workspace ou toda a organização | Decidido |
| Uma regra de gateway fora do repo se afasta da lista real | Não impor por dump no gateway: o gateway só prova a identidade, o `dumpsd` decide | Decidido |
| Preferências de compartilhamento por usuário, papéis, tokens do MCP e log de auditoria pedem um armazenamento que arquivos não dão | Uma interface de armazenamento com duas implementações: SQLite com driver puro Go no volume para o piloto e PostgreSQL depois. O SQL fica portável e as migrações versionadas. O banco existe só no build enterprise (build tag), então o `dumpsd` do núcleo segue só com a biblioteca padrão e `CGO_ENABLED=0`. O driver adiciona um `require` e um `go.sum`, então o build enterprise é um módulo separado ou o CONTRIBUTING ganha uma exceção explícita | Decidido |
| Um token de MCP ou de API roubado | Guardar só o hash, vida curta, preso à identidade Google, revogável e com escopo de publicar e listar os próprios dumps | Obrigatório |
| Os dados de uso viram vigilância de funcionários | Um fluxo único de eventos no servidor, sem conteúdo: ação, autor, id do dump, origem, harness, tamanho e resultado. Relatórios agregados por padrão. Só o dono do dump vê quem o leu. Só admins veem identidade, e só de ações privilegiadas no log de auditoria. Definir a retenção antes do piloto | Decidido |

## Trabalho de preparação que isto deriva

Os itens 1 a 6 vêm das superfícies acima e os 7 a 10 das decisões de acesso, armazenamento e uso. Cada item é uma fatia vertical, numa ordem que destrava a seguinte.

1. **Publicar por HTTPS.** Um endpoint do `dumpsd` que aceita um bundle e um transporte do CLI que o usa, de ponta a ponta numa instância local, com teto de tamanho, timeout e o publicador gravado no manifest.
2. **Modo de auth que verifica identidade (feita: `--auth jwt`).** Um modo que verifica um JWT assinado no estilo OIDC ou IAP, incluindo `hd`, com allowlist ou grupo para os papéis. Usado pela API admin e pelo endpoint de publicação.
3. **Listener pronto para contêiner.** Resolver a questão do loopback (sidecar ou flag de opt-in) e entregar a imagem com probes em `/healthz`. Feito: [container.md](container.md).
4. **Empacotamento Kubernetes.** Manifests para uma réplica, `Recreate`, volume `ReadWriteOnce`, `NetworkPolicy`, snapshots e os valores que a plataforma pede, com os valores da organização mantidos em privado. Feito: [kubernetes.md](kubernetes.md).
5. **`verify` atrás de login (feito).** O `dumps verify` autentica as checagens HTTP com `DUMPS_HTTPS_HEADERS_FILE` e informa uma origem protegida sem credencial como inconclusiva (saída 6) em vez de falha. A credencial vai ao host de `DUMPS_URL`, que pode diferir da origem de admin para a qual foi feita, então use só configs de destino em que você confia, como no `publish`. Veja [configuration.md](configuration.md#verificar-uma-instância).
6. **Perfil enterprise do `dump-this`.** Apontar por padrão para o destino interno, com os fallbacks de audiência verificada, entregue como overlay privado.
7. **Acesso por dump a cada leitura.** Fazer o `dumpsd` servir os artefatos no build enterprise e verificar o chamador contra a lista de acesso do manifest em cada leitura.
8. **Interface de armazenamento e configurações da conta.** A interface, a implementação SQLite, as migrações e a tela de conta com o compartilhamento padrão.
9. **Eventos de uso e telas de admin.** O fluxo de eventos, a retenção e as visões agregadas no painel de admin.
10. **Eval da matriz de ACL.** Uma matriz de teste de usuário, papel, visibilidade e ação contra o resultado esperado, rodando no CI com o novo modo de auth.

## Decisões em aberto

- Quem aprova o piloto na organização.
- Quem pode publicar: todo o domínio ou um grupo (as categorias de acesso decidem, mas o papel padrão está em aberto).
- Quem pode sobrescrever um id existente.
- Sidecar ou bind por opt-in para o listener.
- Se um grupo de confiança por instância basta até o acesso por dump chegar.

## Fora de escopo

Subir a infraestrutura, um backend S3, o login Google nativo dentro do `dumpsd` (a proposta de roadmap) e qualquer mudança no código. Isso vem depois desta página.
