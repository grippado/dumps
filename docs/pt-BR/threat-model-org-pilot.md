# Threat model: piloto de uma organização em Kubernetes

**Status:** proposta. Nada aqui está implementado. Esta página é o threat model curto que vem antes do trabalho de preparação, para que cada mudança aponte para uma decisão e não para uma opinião.

Ela cobre um único formato de implantação: uma organização roda o dumps na própria plataforma Kubernetes, leitores e publicadores entram com as contas Google Workspace da organização, e o `dump-this` publica por padrão na instância interna. Parte de [security.md](security.md), [auth.md](auth.md), [enterprise.md](enterprise.md) e da [proposta de roadmap](enterprise-roadmap.md). Hostnames, tenants, nomes de grupo e políticas da organização ficam em configuração privada, nunca neste repositório.

## O que muda em relação a hoje

| Hoje | No piloto |
|------|-----------|
| Publicar é ssh e rsync para um host | Um pod não tem ssh. Publicar exige um caminho HTTPS autenticado |
| A única checagem de identidade do `dumpsd` é Cloudflare Access ou Tailscale | A identidade vem do ingress da plataforma e do Google Workspace |
| `dumpsd serve` recusa qualquer `--listen` fora do loopback | Um ingress e as probes do kubelet não alcançam o loopback do pod |
| O estado é um diretório com `flock` | Um volume persistente, um único escritor |
| Leitores são públicos, a menos que exista um portão antes | Toda rota, leitores incluídos, precisa ficar atrás do portão |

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
| Leitores de um time leem os dumps de outro | O SSO não resolve: todos os dumps dividem uma origem ([security.md](security.md)). Uma instância por grupo de confiança | Aceitar no piloto, um grupo de confiança |

### 2. API admin (`/_dumps/api/*`)

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| Qualquer pod do cluster chama a API e define o `Origin` sozinho | `NetworkPolicy` para que só o ingress alcance o pod, mais o `dumpsd` verificando o chamador por conta própria, sem confiar na rede | Obrigatório |
| O `dumpsd` só verifica JWT do Cloudflare Access, então atrás de outro portão não verificaria nada | Modo de auth novo que verifica um JWT assinado no estilo OIDC ou IAP: assinatura, `iss`, `aud`, `exp`, `nbf` e `hd` para Workspace. Falhar fechado, como o modo Access | Obrigatório, modo novo |
| Qualquer funcionário logado arquiva ou apaga qualquer dump | Papéis separados: leitor, publicador, admin. Autorização por grupo ou allowlist, porque um login Google bem-sucedido não é autorização | Obrigatório |

### 3. Caminho de publicação sem ssh

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| Um shell no pod ou `kubectl cp` vira a rota de publicação | Não usar. Criar um endpoint de publicação no `dumpsd` que recebe um bundle por HTTPS e roda o mesmo código de `prepare` e `activate` | Obrigatório |
| Credencial compartilhada de longa duração vaza da configuração do agente | Preferir token de curta duração ligado à identidade Google da pessoa. Credencial de serviço só para automação, com escopo de publicação, rotacionada, nunca em repositório | Obrigatório |
| Bundle grande demais ou malformado, path traversal | Reaproveitar as regras de id e as checagens de symlink e caminho de `prepare` e `activate`. Adicionar teto de tamanho e timeout de requisição. Rejeitar qualquer coisa fora da pasta do id | Obrigatório |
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
| O bind só em loopback bloqueia o ingress e as probes | Escolher um: um proxy sidecar no pod que escuta no IP do pod e encaminha ao loopback, ou uma flag explícita de opt-in para bind fora do loopback, válida só com um modo de auth que verifica identidade | Em aberto |
| A imagem do contêiner carrega mais que o necessário | Construir de um release com tag, fixar por digest, rodar como não-root com sistema de arquivos raiz somente leitura, gravável só no volume. O `dumpsd` usa só a stdlib e `CGO_ENABLED=0` | Obrigatório |

### 6. O agente `dump-this`

| Ameaça | Mitigação | Decisão |
|--------|-----------|---------|
| Material interno vai para um destino público ou pessoal | O perfil enterprise aponta por padrão para a instância interna. Os fallbacks (a conta Claude logada, o ChatGPT Sites no Codex) só valem quando a audiência é verificada como privada à organização, como o [enterprise.md](enterprise.md) já diz | Obrigatório |
| O agente publica com conta pessoal numa máquina corporativa | A skill usa a conta já logada e nunca troca de conta | Manter |
| Destino, token ou política commitados num repositório | Mantê-los numa configuração gerenciada privada ou num overlay de plugin | Obrigatório |

## Trabalho de preparação que isto deriva

Cada item é uma fatia vertical, numa ordem que destrava a seguinte.

1. **Publicar por HTTPS.** Um endpoint do `dumpsd` que aceita um bundle e um transporte do CLI que o usa, de ponta a ponta numa instância local, com teto de tamanho, timeout e o publicador gravado no manifest.
2. **Modo de auth que verifica identidade.** Um modo que verifica um JWT assinado no estilo OIDC ou IAP, incluindo `hd`, com allowlist ou grupo para os papéis. Usado pela API admin e pelo endpoint de publicação.
3. **Listener pronto para contêiner.** Resolver a questão do loopback (sidecar ou flag de opt-in) e entregar a imagem com probes em `/healthz`.
4. **Empacotamento Kubernetes.** Manifests para uma réplica, `Recreate`, volume `ReadWriteOnce`, `NetworkPolicy`, snapshots e os valores que a plataforma pede, com os valores da organização mantidos em privado.
5. **`verify` atrás de login.** Deixar o `dumps verify` se autenticar, para que as checagens de promoção funcionem numa instância com portão.
6. **Perfil enterprise do `dump-this`.** Apontar por padrão para o destino interno, com os fallbacks de audiência verificada, entregue como overlay privado.

## Decisões em aberto

- Quem aprova o piloto na organização.
- Se os publicadores são todo o domínio ou um grupo.
- Quem pode sobrescrever um id existente.
- Sidecar ou bind por opt-in para o listener.
- Se um grupo de confiança por instância basta para o piloto.

## Fora de escopo

Subir a infraestrutura, um backend S3, o login Google nativo dentro do `dumpsd` (a proposta de roadmap) e qualquer mudança no código. Isso vem depois desta página.
