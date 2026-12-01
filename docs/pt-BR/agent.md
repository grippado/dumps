# dump-this: um dump feito por especialista, no seu harness favorito

`dump-this` é uma skill que transforma um pedido, um arquivo ou a conversa atual numa página HTML
caprichada e autocontida. Antes de escrever, ela escolhe o especialista que o trabalho pede e
segue a receita dele:

| Tipo | Especialista | O que você recebe |
|---|---|---|
| report | analista sênior | TL;DR primeiro, achados com evidência e confiança, recomendações |
| story | editor de revista | abertura com números-chave, elenco, linha do tempo real, viradas |
| slides | coach de apresentação | uma ideia por slide, teclado e swipe, notas, exporta para PDF |
| dashboard | especialista em visualização de dados | KPIs, o gráfico certo para cada pergunta em SVG inline, dados brutos |
| doc | redator técnico | sumário, passos com botão de copiar, tabelas de referência |
| comparison | conselheiro de decisão | veredito primeiro, critérios com peso, card por opção |
| changelog | gerente de release | mudanças agrupadas, quebras com o passo de migração |
| landing | profissional de marketing de produto | título com o benefício, prova, recursos, chamada para ação |

Toda página segue também uma base comum: tema claro e escuro, legível no celular, acessível,
resposta primeiro e só dados reais (a skill nunca inventa número, data ou citação).

**A skill pergunta onde publicar.** Antes de entregar, ela oferece os destinos dumps que você
registrou ([`dumps dest add`](configuration.md#destinos)), um Claude Artifact quando roda no Claude,
o ChatGPT Sites quando roda no ChatGPT ou no Codex, e só o arquivo HTML (sem destino registrado,
oferece a config padrão do dumps, depois de verificada). Ela não pergunta quando o pedido já diz o
destino, quando você já escolheu um para a mesma página, quando o perfil é `file` ou quando a
execução não é interativa. Com o perfil
`native`, nenhum destino dumps é oferecido.

**O perfil define a recomendação e a rota sem interação.** Defina `DUMP_THIS_PUBLISHER` como `dumps`, `native`, `file`
ou `auto`:

| Valor | Entrega |
|---|---|
| `dumps` | Confere `dumps config`, publica no servidor configurado e devolve o link. |
| `native` | Usa o publicador do harness autenticado: Claude Artifacts, ChatGPT Sites ou outra integração disponível. Nunca usa o CLI dumps como fallback. |
| `file` | Mantém o HTML no workspace local aprovado. |
| `auto` | Prioriza o publicador nativo disponível, depois um CLI dumps verificado e, por último, o arquivo HTML. |

Um perfil pessoal de máquina com acesso ao CLI pode escolher seu servidor dumps configurado. Um
perfil hospedado de trabalho pode usar o publicador nativo da conta ou workspace ativo do Claude ou
ChatGPT quando o harness o expuser. A skill não troca de conta nem muda silenciosamente de uma
rota nativa para um host pessoal. Se o harness atual não puder publicar,
ela deixa o HTML pronto e informa que ainda não publicou.

A skill mora em [`agents/skills/dump-this`](../../agents/skills/dump-this): o `SKILL.md` e as
receitas em `recipes/`.

Para ver os limites de conta e compartilhamento dos publicadores nativos, leia
[`recipes/publishing.md`](../../agents/skills/dump-this/recipes/publishing.md).

## O dial de estilo: do conservador à inovação máxima

A dump-this é opinativa. Ela recusa o visual padrão de artefato (abertura centralizada com
gradiente, três cards iguais, emoji como ícone, sombra em tudo) e decide quanto ousar a partir das
suas próprias palavras:

| Nível | Como pedir | O que muda |
|---|---|---|
| 1 clássico | "sóbrio", "conservador", "para a diretoria" | grid rígido, quase preto no branco, um acento contido, sem animação |
| 2 refinado | "limpo", "minimalista", "elegante" | grotesca moderna, filetes no lugar de sombra, um detalhe perfeito |
| 3 ousado (padrão) | nada, ou "ousado" | tipografia de display, títulos enormes, layout editorial assimétrico, uma assinatura feita do conteúdo |
| 4 experimental | "pode chutar o balde", "experimental", "inovação máxima", "disruptivo" | um conceito forte primeiro (capa de jornal, painel de instrumentos, pôster suíço), SVG gerado dos dados, narrativa por rolagem |

Também dá para pedir uma direção de arte em prosa ("como um pôster suíço", "revista japonesa",
"estética de terminal"). Conteúdo e acessibilidade nunca mudam com o dial: contraste, teclado,
movimento reduzido e layout de celular valem em todo nível. Toda página termina com uma linha de
colofão com o nível e o conceito.

```text
/dump-this relatório sóbrio para a diretoria sobre os custos do trimestre
/dump-this slides para o meetup, com cara de pôster suíço
/dump-this dashboard do release, inovação máxima
```

Veja um exemplo de cada tipo e nível em
[grippado.github.io/dumps/examples](https://grippado.github.io/dumps/examples/).

## Pacotes de estilo

Um pacote Style Pack v1 acrescenta tokens de design, voz, exemplos e regras de apresentação ao dial
de estilo. Cada pacote mantém os quatro níveis e declara os formatos de conteúdo que suporta. A
[prévia Caderno de campo](https://grippado.github.io/dumps/style-packs/) aplica um pacote de landing
page nos quatro níveis. Veja o [formato e o validador](style-packs.md) para criar uma contribuição.

## Claude Code

**Só a skill (sem clonar nada).** Rode num terminal qualquer; isso baixa a skill e descompacta na
pasta de skills do Claude Code:

```bash
mkdir -p ~/.claude/skills
```

```bash
curl -fsSL https://grippado.github.io/dumps/dump-this.zip -o /tmp/dump-this.zip
```

```bash
unzip -oq /tmp/dump-this.zip -d ~/.claude/skills
```

Abra uma sessão nova do Claude Code e digite:

```text
/dump-this um relatório do que mudou nesta PR
```

Também dá para só pedir ("faz um dump disso em slides"): a skill se ativa sozinha.

**Com o CLI do dumps (para também publicar no seu domínio).** Clone o repo uma vez e rode o
instalador de dentro da pasta do repo (`cli/dumps` é o script do CLI dentro do repo):

```bash
git clone https://github.com/grippado/dumps
```

```bash
cd dumps
```

```bash
cli/dumps install-agent claude
```

Isso cria symlinks de `agents/skills/dump-this` para `~/.claude/skills/dump-this` e do comando
para `~/.claude/commands/dump-this.md`, então um `git pull` no repo atualiza tudo
(`CLAUDE_CONFIG_DIR` é respeitado). Coloque o CLI no PATH para a skill conseguir publicar:
`ln -s "$PWD/cli/dumps" ~/.local/bin/dumps`.

## Codex

**Só a skill (sem clonar nada):**

```bash
mkdir -p ~/.codex/skills
```

```bash
curl -fsSL https://grippado.github.io/dumps/dump-this.zip -o /tmp/dump-this.zip
```

```bash
unzip -oq /tmp/dump-this.zip -d ~/.codex/skills
```

Abra uma sessão nova do Codex e peça um dump em palavras ("faz um dump disso como dashboard").

**Com o CLI do dumps:** de dentro da pasta do repo clonado (veja Claude Code acima), rode
`cli/dumps install-agent codex`. Ele cria o symlink da skill em `~/.codex/skills/dump-this` e o
prompt `/prompts:dump-this` em `~/.codex/prompts/dump-this.md` (`CODEX_HOME` é respeitado).

## claude.ai (Skills)

1. Baixe o [dump-this.zip](https://grippado.github.io/dumps/dump-this.zip) (montado a partir
   deste repo a cada publicação da landing).
2. No claude.ai, abra Configurações, Capacidades, Skills, e suba o zip. As Skills precisam estar
   habilitadas na sua conta ou organização.
3. Num chat, peça "faz um dump disso como dashboard" ou anexe um arquivo e peça um relatório.

O Claude monta a página como Artifact HTML na conta autenticada. O compartilhamento segue as
regras dessa conta; Artifacts do Claude for Work ficam dentro da organização. A saída segue as
mesmas receitas de especialista do Claude Code.

## ChatGPT (GPT personalizado ou Projeto)

O ChatGPT não carrega pastas de skill, então use as instruções compactas:

1. Copie o [dump-this-chatgpt.txt](https://grippado.github.io/dumps/dump-this-chatgpt.txt)
   (fonte: [`agents/chatgpt/instructions.md`](../../agents/chatgpt/instructions.md)).
2. Cole como instruções de um GPT personalizado, ou de um Projeto, para valer em todo chat dele.
3. Peça um dump. Use ChatGPT Sites no workspace ativo quando estiver disponível e selecionado; caso
   contrário, o ChatGPT entrega o HTML no canvas para você ver a prévia.

A versão compacta leva os mesmos especialistas e regras, condensados para caber no limite de
instruções.

## Publicando com o dumps

Quando você escolhe um destino dumps (ou, sem pergunta, o perfil seleciona
`DUMP_THIS_PUBLISHER=dumps`) e o comando `dumps` confirma o servidor
esperado, a skill publica por você:

```bash
dumps publish <página> --title "<título>" --hidden --source agent
```

- O link funciona na hora, mas o dump fica fora da home pública.
- Na listagem do admin o dump aparece com o selo "do agente" e um botão **Publicar** em destaque:
  revise a página, clique, e ela vai para a home. Pelo terminal: `dumps unarchive <id>`.
- Peça "na home" ou "público" para pular a revisão.
- Republicar com o mesmo `--id` atualiza a página no lugar.

## Publicação Enterprise e interna

Para o serviço interno `dumps.<domínio-da-org>`, use a receita de entrega Enterprise em
[`recipes/enterprise.md`](../../agents/skills/dump-this/recipes/enterprise.md) e o
[guia de configuração Enterprise](enterprise.md). Ela usa um perfil do CLI e um servidor
gerenciados pela organização; `--hidden` não é controle de acesso. O guia cobre proteção do host
inteiro de artefatos por SSO ou VPN, autenticação do admin e distribuição da skill. Harnesses que
rodam só no browser precisam de um conector aprovado para publicar num serviço privado.

## Dicas para dumps melhores

- Diga o tipo quando souber: "faz um dump disso como comparação".
- Dê os dados: anexe o CSV, cole as notas, aponte o arquivo.
- Peça um link estável: "usa o id launch-deck".
- Itere: "faz a linha de KPIs comparar com o mês passado" e republique com o mesmo id.
