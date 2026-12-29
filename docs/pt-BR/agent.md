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
registrou ([`dumps dest add`](configuration.md#destinos)), o
[conector dumps](#publicando-com-o-conector-dumps) quando o harness tem um, um Claude Artifact quando roda no Claude,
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
| `native` | Usa o publicador do harness autenticado: Claude Artifacts, ChatGPT Sites ou outra integração disponível, exceto o conector dumps. Nunca usa o CLI dumps como fallback. |
| `file` | Mantém o HTML no workspace local aprovado. |
| `auto` | Prioriza o publicador nativo disponível, depois um CLI dumps verificado e, por último, o arquivo HTML. |

Um perfil pessoal de máquina com acesso ao CLI pode escolher seu servidor dumps configurado. Um
perfil hospedado de trabalho pode usar o publicador nativo da conta ou workspace ativo do Claude ou
ChatGPT quando o harness o expuser. A skill não troca de conta nem muda silenciosamente de uma
rota nativa para um host pessoal. Se o harness atual não puder publicar,
ela deixa o HTML pronto e informa que ainda não publicou.

O pacote do plugin mora em [`agents/plugins/dump-this`](../../agents/plugins/dump-this), com a
skill em `skills/dump-this/` e suas receitas ao lado. O caminho antigo `agents/skills/dump-this`
continua como link de compatibilidade para o CLI do dumps.

Para ver os limites de conta e compartilhamento dos publicadores nativos, leia
[`recipes/publishing.md`](../../agents/plugins/dump-this/skills/dump-this/recipes/publishing.md).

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
Faça um relatório sóbrio para a diretoria sobre os custos do trimestre.
Faça slides para o meetup com cara de pôster suíço.
Faça um dashboard do release com inovação máxima.
```

Veja um exemplo de cada tipo e nível em
[grippado.github.io/dumps/examples](https://grippado.github.io/dumps/examples/).

## Pacotes de estilo

Um pacote Style Pack v1 acrescenta tokens de design, voz, exemplos e regras de apresentação ao dial
de estilo. Cada pacote mantém os quatro níveis e declara os formatos de conteúdo que suporta. A
[prévia Caderno de campo](https://grippado.github.io/dump-this/style-packs/) aplica um pacote de landing
page nos quatro níveis. Veja o [formato e o validador](style-packs.md) para criar uma contribuição.

## O dump-this tem repositório próprio

A skill `dump-this` agora é mantida como projeto independente em
[grippado/dump-this](https://github.com/grippado/dump-this), com site próprio em
<https://grippado.github.io/dump-this/>. Ela funciona sem servidor dumps, sem conta e sem telemetria. Instale
por lá:

```bash
claude plugin marketplace add grippado/dump-this
claude plugin install dump-this@dump-this
```

```bash
codex plugin marketplace add grippado/dump-this
codex plugin add dump-this@dump-this
```

O que continua igual:

- `dump-this@dumps` continua funcionando. Ele fica fixado em uma tag do repositório standalone, então as instalações existentes atualizam como antes.
- `dumps install-agent` continua funcionando e baixa a skill fixada quando `agents/` não existe.
- A CLI do dumps e o conector continuam sendo publicadores opcionais. A skill continua perguntando antes de publicar em qualquer lugar, e as regras enterprise não mudam.
- A autoria e a licença MIT não mudam, e as URLs do ZIP, do `.txt` e do schema continuam sendo servidas.

Esses caminhos ficam por no mínimo 2 releases e 60 dias, o que durar mais, e a remoção exige aprovação própria. Não deixe `dump-this@dump-this` e `dump-this@dumps` habilitados ao mesmo tempo.

## Claude Code

**Instalação recomendada, pelo plugin.** O marketplace baixa a skill do repositório e mantém a
instalação ligada ao catálogo:

```bash
claude plugin marketplace add grippado/dumps
claude plugin install dump-this@dumps
```

Em uma sessão nova, invoque `/dump-this:dump-this um relatório do que mudou nesta PR` ou peça o
artefato em palavras. Atualize com `claude plugin update dump-this@dumps`; no perfil Cangaço, o
marketplace fica com atualização automática ligada.

**Com o CLI do dumps (para publicar também no seu domínio).** Clone o repo uma vez e coloque só o
CLI no PATH; a skill já vem pelo plugin:

```bash
git clone https://github.com/grippado/dumps
```

```bash
cd dumps
```

```bash
ln -s "$PWD/cli/dumps" ~/.local/bin/dumps
```

`dumps install-agent` liga a skill e o comando `/dump-this` no Claude Code e no Codex. Se este checkout não tem a pasta `agents/`, baixa o tag fixado do `dump-this` em `grippado/dump-this`, verifica o commit e guarda em `~/.cache/dumps/dump-this/`. A skill agora mora nesse repositório; `dump-this@dumps` continua funcionando.

## Codex

Instale pelo marketplace para que o Codex atualize a skill pelo repositório:

```bash
codex plugin marketplace add grippado/dumps
codex plugin add dump-this@dumps
```

Depois peça o artefato em palavras ("faz um dump disso como dashboard"). Para atualizar, rode
`codex plugin marketplace upgrade dumps`.

Para publicar uma atualização, edite o pacote em `agents/plugins/dump-this/skills/dump-this/`,
incremente `version` em `agents/plugins/dump-this/plugin.json` e no frontmatter do `SKILL.md`, e publique a mudança no repositório. O CI falha quando eles
divergem. A página do dump-this agora mora no repositório standalone, e `site/skill/index.html`
só redireciona para lá.
O Claude Code acompanha a origem Git porque o manifesto dele omite uma versão fixa. O ZIP é
regenerado pelo workflow do Pages apenas para o claude.ai.

**Com o CLI do dumps:** de dentro do repo clonado (veja Claude Code acima), coloque `cli/dumps` no
PATH com `ln -s "$PWD/cli/dumps" ~/.local/bin/dumps`.

## claude.ai (Skills)

Comece pela [seção de instalação da página do dump-this](https://grippado.github.io/dump-this/pt-BR/#install): ela leva à listagem no diretório de
plugins da Anthropic. A versão do diretório não publica num servidor dumps. A alternativa manual
abaixo é o pacote deste repositório, para quem publica do claude.ai pelo
[conector do dumps](../../agents/plugins/dump-this/skills/dump-this/publishers/dumps-connector.md). Mantenha só um dos dois.

1. Baixe o [dump-this.zip](https://grippado.github.io/dumps/dump-this.zip) (montado a partir
   deste repo a cada publicação da landing). A versão está no frontmatter do `SKILL.md`. Para
   atualizar, suba o zip novo de novo: o claude.ai não o atualiza sozinho.
2. Envie o zip no claude.ai seguindo a [ajuda da Anthropic sobre skills](https://support.claude.com/en/articles/12512180-use-skills-in-claude): o menu mudou entre
   versões da interface. Skills e execução de código precisam estar habilitadas na sua conta ou
   organização.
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

## Publicando com o conector dumps

Sem CLI, por exemplo no celular, a skill pode publicar pelo
[conector MCP de um servidor dumps](auth.md#publicar-por-mcp). Adicione o conector ao seu assistente
com a URL que o dono do servidor passou e faça login. A skill passa a oferecê-lo como destino.

- A skill só usa o conector quando você o escolhe ou cita. Para material interno, ela entrega o
  arquivo HTML, a menos que você confirme que o conteúdo pode ser público.
- Qualquer pessoa com o link abre a página. Página nova fica fora da home até o dono do servidor a listar.
- Uma página é um arquivo HTML de até 2 MiB.
- Quando o assistente consegue gerar a imagem, a skill envia uma capa para a home e para a prévia do link. Senão, o servidor desenha uma capa genérica, e o dono do servidor pode trocá-la com `dumps thumb <id>`.
- Peça para atualizar a página e a skill envia a nova versão com o mesmo id. O conteúdo anterior se
  perde.
- Quem lista, renomeia e apaga páginas é o dono do servidor.

O conector também funciona sem a skill. A skill acrescenta as receitas dos especialistas e estas regras.

## Publicação Enterprise e interna

Para o serviço interno `dumps.<domínio-da-org>`, use a receita de entrega Enterprise em
[`recipes/enterprise.md`](../../agents/plugins/dump-this/skills/dump-this/recipes/enterprise.md) e o
[guia de configuração Enterprise](enterprise.md). Ela usa um perfil do CLI e um servidor
gerenciados pela organização; `--hidden` não é controle de acesso. O guia cobre proteção do host
inteiro de artefatos por SSO ou VPN, autenticação do admin e distribuição da skill. Harnesses que
rodam só no browser precisam de um conector aprovado para publicar num serviço privado; a skill não
usa o conector dumps para isso.

## Dicas para dumps melhores

- Diga o tipo quando souber: "faz um dump disso como comparação".
- Dê os dados: anexe o CSV, cole as notas, aponte o arquivo.
- Peça um link estável: "usa o id launch-deck".
- Itere: "faz a linha de KPIs comparar com o mês passado" e republique com o mesmo id.
