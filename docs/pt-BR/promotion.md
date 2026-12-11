# Promover uma versão

Um `dumpsd` novo chega às instâncias reais em três degraus, sempre nesta ordem: local, depois um host intermediário, depois o celular. Um degrau só começa quando o anterior passou, e o celular ainda exige o ok explícito do dono. Todo degrau termina com um resultado registrado. Nada aqui é automatizado: você roda cada comando e anota o que aconteceu.

Os hosts estão descritos em [hosts/linux.md](hosts/linux.md), [hosts/macos.md](hosts/macos.md) e [hosts/android-termux.md](hosts/android-termux.md). Os comandos usados aqui estão descritos em [configuration.md](configuration.md). Nesta página, `dumps` é o `cli/dumps` do checkout que você está promovendo.

## Regras

- A versão vem do git. Num commit com a tag exata `vX.Y.Z`, a versão é `X.Y.Z`. Em qualquer outro commit, é o hash do último commit que tocou `server/`. Com mudanças não commitadas em `server/`, é `<hash>-dirty.<checksum>`.
- O degrau 1 pode rodar num commit candidato sem tag. Os degraus 2 e 3 rodam só a partir de um checkout da tag de release. Registre o degrau como `falhou` para um build fora da tag e para qualquer versão que não seja `X.Y.Z`, com ou sem `-dirty`: nada no CLI impõe isso, então a checagem é sua.
- Criar a tag é decisão do dono. Esta página descreve a regra e nunca a executa.
- Confira o build antes dos degraus 2 e 3. O primeiro comando deve imprimir a tag e o segundo não deve imprimir nada, em nenhum caminho: a barra vem de `web/` e o CLI de `cli/`, não só de `server/`.

```bash
git describe --tags --exact-match HEAD
```

```bash
git status --porcelain
```

- Dê a cada instância real um destino registrado (`dumps dest add`, veja [Destinos](configuration.md#destinos)) e passe `--to <destino>` em todo comando dos degraus 2 e 3. Sem `--to`, o comando usa a sua config padrão, que pode ser uma instância real.
- `./page.html` nesta página é qualquer HTML pequeno que você cria para a checagem, por exemplo um com um título. O dump de checagem é publicado com `--hidden`, então nunca aparece numa home, e é removido ao fim de cada degrau.
- Para voltar atrás, veja [Voltar atrás](#voltar-atrás).

## Registre os resultados

Copie esta tabela e preencha conforme avança. Use `passou`, `falhou` ou `não testado`, com a versão e a data.

| Degrau | Resultado | Versão | Data |
|--------|-----------|--------|------|
| 1. Local, instância isolada | | | |
| 2. Host intermediário | | | |
| Ok do dono para o celular | | | |
| 3. Celular | | | |

Se um degrau falhar, pare, registre `falhou` com o comando que falhou e o código de saída, e marque os seguintes como `não testado`.

## Degrau 1: local, instância isolada

O objetivo é uma instância que não divide nada com uma real: raiz, portas, config e dados próprios, com o admin aberto por `localhost`. Escolha um diretório vazio e chame-o de `<dir>`. Escolha duas portas livres; os exemplos usam 18990 e 18991. Rode todos os comandos num shell sem nenhuma variável `DUMPS_*` exportada além do `DUMPS_CONFIG` definido abaixo, para que nada do ambiente se sobreponha à config.

1. Crie a raiz.

```bash
mkdir -p <dir>/root
```

2. Escreva `<dir>/config` com estas linhas.

```text
DUMPS_HOST=local
DUMPS_ROOT=<dir>/root
DUMPS_URL=http://localhost:18990
DUMPS_LISTEN=127.0.0.1:18990
DUMPS_ADMIN_LISTEN=127.0.0.1:18991
DUMPS_SERVICE=none
```

3. Aponte o CLI para ela e confira a configuração efetiva. A raiz, a URL e os listeners devem ser os de cima, `host` deve ser `local` e `service` deve ser `none`: é isso que impede o `install-dumpsd` de tocar num serviço real. Repita o export e essa conferência em cada terminal que usar.

```bash
export DUMPS_CONFIG=<dir>/config
```

```bash
dumps config
```

4. Compile e instale o `dumpsd` na raiz isolada. Ele roda os testes de Go antes. Ele imprime a versão instalada.

```bash
dumps install-dumpsd
```

5. Publique uma página. Isso também grava a barra, que o `verify` compara.

```bash
dumps publish ./page.html --id promotion-check
```

6. Num segundo terminal com o mesmo `DUMPS_CONFIG`, sirva. Deixe rodando.

```bash
dumps serve-local
```

7. De volta ao primeiro terminal, rode o verify. Ele deve imprimir quatro linhas `ok` e sair com 0.

```bash
dumps verify
```

8. Abra `http://localhost:18990/promotion-check/` e `http://localhost:18991/_dumps/` no navegador. Use `localhost`, não `127.0.0.1`: o admin compara o cabeçalho `Origin` como texto exato. Arquive e desarquive a página pelo admin.

9. Ensaio opcional do retorno. Pare o `serve-local`, faça checkout da tag de release anterior, rode `dumps install-dumpsd`, faça checkout do candidato de novo, rode `dumps install-dumpsd` mais uma vez, depois siga [Voltar atrás](#voltar-atrás) e termine com `dumps rollback-dumpsd`.

10. Pare o `serve-local` com Ctrl-C e confirme que as portas ficaram livres. Apague `<dir>` quando não precisar mais dele.

Resultado: `passou` quando os passos 3 a 8 se comportam como escrito. Registre `falhou` com o primeiro comando que não se comportou.

## Degrau 2: host intermediário

É o host sempre ligado em que você confia antes do celular. Faça checkout da tag de release, confira o build como em [Regras](#regras) e rode tudo com `--to <destino>`.

1. Instale o binário novo. Ele testa, compila para o destino, troca o `bin/dumpsd`, guarda o binário substituído como `bin/dumpsd.<versão>` (quando o instalado responde a `version` e difere do novo) e atualiza o serviço.

```bash
dumps install-dumpsd --to <destino>
```

2. Se for uma atualização a partir da v1.1.0, faça agora os passos manuais de [Atualizar da v1.1.0 para a v1.2.x](#atualizar-da-v110-para-a-v12x).

3. Rode o verify. Aqui só a `barra` pode falhar, porque a barra nova ainda não foi gravada. Qualquer outra checagem que falhe encerra o degrau.

```bash
dumps verify --to <destino>
```

4. Publique uma vez, para gravar a barra nova, e rode o verify de novo. A checagem `barra` falha numa instância nova, ou depois de um install com barra nova, até esse publish. As páginas publicadas antes guardam a barra antiga: ela só chega a cada uma num publish posterior dela.

```bash
dumps publish ./page.html --id promotion-check --hidden --to <destino>
```

```bash
dumps verify --to <destino>
```

5. Abra no navegador a home, o `promotion-check` e o admin do destino.

6. Remova o dump de checagem.

```bash
dumps rm promotion-check --to <destino>
```

Resultado: `passou` quando o segundo `verify` sai com 0 e a checagem no navegador funciona. Saída 3 significa que o host não foi alcançado por ssh, 4 que uma checagem falhou, e 6 que `home`, `manifesto` ou `barra` não puderam rodar porque a origem é protegida: registre `parcial` com o código de saída, depois defina `DUMPS_HTTPS_HEADERS_FILE` e rode de novo, ou faça essas checagens no navegador e diga isso. A saída 6 vem de uma heurística (redirecionamento de login para outro host, 401, ou 403 com cabeçalho de portão), e o `verify` só lê o arquivo de credencial no transporte ssh: num destino só https ele não roda, então confira por um destino ssh da mesma instância.

O `verify` tem limites. A checagem `versão` lê o binário instalado, não o processo que responde por HTTP, então um serviço que não foi reiniciado ainda passa nela. As checagens HTTP rodam da sua máquina e só enviam credencial quando `DUMPS_HTTPS_HEADERS_FILE` está definido, então um destino atrás de login as deixa inconclusivas (saída 6). O `verify` nunca imprime essa credencial. Um repositório sem versão para comparar ainda passa em `versão`, sem comparar nada. Veja [Verificar uma instância](configuration.md#verificar-uma-instância).

## O ok do dono para o celular

Antes do degrau 3, o dono da instância escreve um ok explícito na tabela de resultados: quem, quando e qual versão. Sem ele, o degrau 3 fica `não testado`. Um degrau 2 que passou não é um ok.

## Degrau 3: celular

Os mesmos comandos do degrau 2, com o destino do celular. O serviço é `termux-runit`.

1. Instale.

```bash
dumps install-dumpsd --to <destino>
```

2. Faça os passos manuais de atualização a partir da v1.1.0, se valerem, no Caddyfile do celular. O Caddy roda lá como serviço runit, então recarregue-o como descrito em [Atualizar da v1.1.0 para a v1.2.x](#atualizar-da-v110-para-a-v12x).

3. Rode o verify, publique uma vez e rode o verify de novo, como no degrau 2. O primeiro `verify` só pode falhar na `barra`.

```bash
dumps verify --to <destino>
```

```bash
dumps publish ./page.html --id promotion-check --hidden --to <destino>
```

```bash
dumps verify --to <destino>
```

4. Abra no navegador a home na URL pública do celular.

5. Remova o dump de checagem.

```bash
dumps rm promotion-check --to <destino>
```

Resultado: `passou` quando o segundo `verify` sai com 0.

## Atualizar da v1.1.0 para a v1.2.x

Instalar o binário não muda o Caddyfile que você já roda. Um servidor que serve `/manifest.webmanifest` pelo Caddy precisa de duas linhas que entraram no `deploy/Caddyfile` depois da v1.1.0. Faça isto em cada host que roda Caddy, depois do `install-dumpsd`.

1. Copie estas duas linhas do `deploy/Caddyfile` para o bloco do site público do Caddyfile em uso, ao lado da linha `root`.

```text
@manifest path /manifest.webmanifest
header @manifest Content-Type application/manifest+json
```

2. Recarregue o Caddy. Num host com systemd:

```bash
sudo systemctl reload caddy
```

   No celular, onde o Caddy é um serviço runit (use o nome com que foi registrado; `SVDIR=$PREFIX/var/service sv status` lista os serviços):

```bash
SVDIR=$PREFIX/var/service sv restart caddy
```

   Num Mac, onde o Caddy roda por `caddy run` ou por um agente launchd seu, recarregue-o com o Caddyfile em uso, ou reinicie o processo:

```bash
caddy reload --config <Caddyfile>
```

3. Refaça a home, o manifesto do PWA e os ícones.

```bash
dumps regen --to <destino>
```

4. Rode o verify. A checagem `manifesto` deve passar.

```bash
dumps verify --to <destino>
```

A barra é um passo à parte. A barra nova só é gravada num `dumps publish`, então `barra` falha até o próximo, e toda página publicada antes mantém a barra que tinha. Republique uma página para dar a ela a barra nova.

## Voltar atrás

O `install-dumpsd` guarda o binário que substituiu como `bin/dumpsd.<versão>` na raiz, e só o último. O `rollback-dumpsd` devolve essa cópia.

```bash
dumps rollback-dumpsd --to <destino>
```

O que esperar:

- Ele só reinicia o serviço. Não reescreve a unit nem o plist, então uma mudança que o `install-dumpsd` fez neles permanece. Com `DUMPS_SERVICE=none` não há o que reiniciar.
- O binário que ele substitui é guardado do mesmo jeito, então rodar de novo avança.
- Sai com 4 quando ainda não há cópia, o que acontece antes do primeiro `install-dumpsd` que substituiu um binário ou quando o binário instalado não respondeu a `version`, ou quando há mais de um `bin/dumpsd.*` na raiz (deixe só o que quer restaurar).
- Sai com 5 quando o binário foi trocado, mas o `version` final falhou. Confira o `bin/dumpsd` e o serviço.
- Um segundo `install-dumpsd` substitui a cópia, então volte atrás antes de instalar de novo.
- Ele não desfaz a barra gravada por um publish, então a `barra` pode falhar depois de um retorno até você publicar a partir do checkout mais antigo.
- Se um release posterior mudar as flags com que o serviço roda, o binário mais antigo pode não subir sob a unit mais nova.

Para verificar um retorno, faça checkout da tag da versão a que você voltou e rode `dumps verify --to <destino>`. A partir de um checkout mais novo, `versão` aponta a diferença, e isso está certo. As versões até a v1.2.0 não têm `verify` nem `rollback-dumpsd`: nesse caso, confie na versão que o `rollback-dumpsd` imprime no fim e abra a home à mão.

## Códigos de saída

| Código | Significado neste roteiro |
|--------|---------------------------|
| 0 | O comando funcionou |
| 1 | Problema de uso ou de preparo local |
| 3 | O host não foi alcançado por ssh |
| 4 | Um passo remoto ou uma checagem do `verify` falhou |
| 6 | Só no `verify`: nada falhou, mas uma checagem HTTP ficou inconclusiva porque a origem é protegida e não há credencial configurada. Registre `parcial`, não `passou` |
| 5 | `install-dumpsd` ou `rollback-dumpsd` trocou o binário, mas o `version` final falhou. Confira o `bin/dumpsd` e o serviço; depois de um `install-dumpsd`, `dumps rollback-dumpsd` volta atrás |

A tabela completa está em [architecture.md](architecture.md#códigos-de-saída-do-cli).
