# Empacotamento para Kubernetes

Manifestos para uma instância de organização do `dumpsd` no Kubernetes, montados com kustomize. Eles implementam a superfície de armazenamento e execução do [threat model](threat-model-org-pilot.md) (seção 5) sobre a imagem de [container.md](container.md) e o modo `jwt` de [auth.md](auth.md).

Nada neste repositório pertence a uma organização. Todo hostname, issuer, audience, domínio, grupo, registry, namespace e storage class em `deploy/kubernetes` é um placeholder como `example.com`. Mantenha os valores reais num overlay privado, no repositório da própria organização, e nunca os copie de volta para cá.

## Estrutura

| Caminho | O que é |
|---------|---------|
| `deploy/kubernetes/base` | `Deployment`, `Service`, `PersistentVolumeClaim`, `ServiceAccount` e `NetworkPolicy`. Sozinho não vira uma instância funcional: precisa do `ConfigMap` `dumps-config`, de uma imagem e de um seletor real do namespace do ingress |
| `deploy/kubernetes/snapshot` | Um `VolumeSnapshot` do `dumps-data` |
| `deploy/kubernetes/components/restore-from-snapshot` | Um component do kustomize que faz o claim nascer de um `VolumeSnapshot` |
| `deploy/kubernetes/examples/overlay` | O overlay privado, com placeholders: imagem por digest, o `ConfigMap`, as listas de papéis, o namespace do ingress e a storage class |
| `deploy/kubernetes/examples/restore` | O overlay de exemplo mais o component de restauração, para o teste de restauração |

## O que a base faz

- Uma réplica com a estratégia `Recreate` e um claim `ReadWriteOnce` (10Gi por padrão). O `flock` protege um nó, não um sistema de arquivos compartilhado, e um rolling update com sobreposição poria dois escritores no volume. Não aumente `replicas` e não troque a estratégia.
- O pod roda como `65532` com sistema de arquivos raiz somente leitura, `allowPrivilegeEscalation: false`, todas as capabilities removidas e o perfil seccomp `RuntimeDefault`. O token da service account não é montado e os service links ficam desligados. Só `/data` é gravável.
- Uma `NetworkPolicy` seleciona o pod e permite entrada só do namespace que roda o ingress controller, na porta do contêiner. Ela não restringe a saída: o `dumpsd` precisa alcançar a URL do JWKS por HTTPS e seu cluster pode precisar de DNS, então adicione uma política de egress no overlay privado se a plataforma exigir.
- Uma liveness probe em `GET /healthz`. Veja [Probes](#probes).

## Decisão: `--listen-any` com `--auth jwt`

O [container.md](container.md) oferece dois caminhos para alcançar o listener. Este pacote usa `--listen=0.0.0.0:8090 --listen-any` junto com `--auth=jwt`, pelos motivos abaixo:

- O padrão sidecar exige um contêiner de proxy e a configuração dele, que são da plataforma e não estão neste repositório. Um pacote que depende de uma peça que ninguém aqui entrega não roda.
- O `jwt` faz o `dumpsd` verificar o token assinado, `iss`, `aud`, `exp`, a claim `hd` e os papéis em toda rota de API. A checagem não depende da rede, que é o que o threat model pede na seção 2. A `NetworkPolicy` é uma segunda camada, não a única.
- O kubelet alcança o `/healthz` direto no IP do pod, então nenhum proxy precisa encaminhá-lo sem login.

O `--listen-any` só é aceito com um modo que verifica identidade, então este pacote não vira `--auth none` nem `tailscale` por engano: o servidor se recusa a subir. Se sua plataforma já põe um proxy no pod e você prefere o sidecar, tire `--listen` e `--listen-any` de `args` e mantenha `--auth=jwt`.

O `--publish` está ligado, porque um pod não tem ssh. O servidor se recusa a subir quando o `--origin` tem a mesma origem do `--base-url`, então o host de admin e publicação precisa ser diferente do host dos artefatos. Ninguém publica nem administra até você listar pessoas ou grupos em `--role-publisher` e `--role-admin`; o padrão não concede nenhum papel de API. A leitura dos dumps não é decidida pelo `dumpsd` aqui: quem decide é o contêiner que serve `dumps/` e o portão da plataforma, e o `--allow` não vale para eles.

## O que este pacote não inclui

- **O processo que serve `dumps/`.** O `dumpsd serve` responde só `/_dumps/api/*` e `/healthz`, e o `--static` só é permitido com `--auth none`, ou com `--auth jwt --serve-dumps`. Os leitores recebem os arquivos de um segundo contêiner que você adiciona ao pod, montando o mesmo volume somente leitura. A imagem e a configuração dele são da plataforma, e ele precisa ficar atrás do mesmo portão de todas as outras rotas. Com `--auth jwt --static --serve-dumps`, o `dumpsd` pode servir os artefatos por conta própria e deixa só o dono ou um admin ler cada dump; compartilhar entre pessoas ou grupos ainda não existe. Sem essa flag, o portão dos leitores é o da plataforma, não o do `dumpsd`.
- **O `Ingress`, o gateway ou a definição de workload da plataforma.** Pertencem à plataforma. A seção [Valores que a plataforma precisa](#valores-que-a-plataforma-precisa) lista o que eles precisam fornecer.
- **A barra.** Uma instância nova não tem `dumps/_/dumps-bar.js` e a publicação por HTTPS não a grava. Veja [configuration.md](configuration.md).
- **Snapshots agendados.** Veja [Snapshots](#snapshots).
- **Requests e limits de CPU e memória.** Não foram medidos, então a base não define nenhum. Defina no overlay e mantenha o limite de memória acima do limite descompactado da publicação (`--publish-max-unpacked`, 256 MiB por padrão).

## Valores que a plataforma precisa

Mantenha todos no overlay privado.

| Valor | Onde entra | Notas |
|-------|------------|-------|
| Repositório e digest da imagem | `images` no overlay | Implante por digest, não por tag. O workflow de release imprime o digest |
| `DUMPS_BASE_URL` | `ConfigMap` | URL pública do host dos artefatos |
| `DUMPS_ADMIN_ORIGIN` | `ConfigMap` | Origem exata do host de admin e publicação. Diferente da URL base. É comparada como string exata com o header `Origin` que o navegador envia (sem barra final, esquema, host, caixa e porta idênticos), senão todo `POST` responde `403` |
| `DUMPS_JWT_ISSUER`, `DUMPS_JWT_AUDIENCE`, `DUMPS_JWT_JWKS_URL` | `ConfigMap` | Precisam bater com os tokens que seu gateway encaminha. Confirme com o provedor; os exemplos de [auth.md](auth.md) não são verificados |
| `DUMPS_JWT_HEADER`, `DUMPS_JWT_ALG` | `ConfigMap` | O header que leva o token e o único algoritmo aceito |
| `DUMPS_HD` | `ConfigMap` | O domínio do Google Workspace que a claim `hd` precisa igualar |
| `--role-publisher`, `--role-admin`, opcionalmente `--allow` | patch em `args` | E-mails ou `@grupo`, repetíveis. O `--allow` restringe só quem pode chamar as rotas de API; ele não protege os artefatos, que o contêiner da plataforma serve |
| Labels do namespace do ingress | patch na `NetworkPolicy` | O valor da base é `REPLACE` e não casa com nada, então uma base aplicada por engano nega toda entrada |
| Storage class e tamanho | patch no `PersistentVolumeClaim` | A classe precisa suportar `VolumeSnapshot` para a próxima seção |
| Roteamento | `Ingress` ou gateway da plataforma | Os dois hosts chegam ao `Service` na porta 80 (porta `http` do contêiner), toda rota atrás do portão, com a plataforma colocando o header de token indicado em `DUMPS_JWT_HEADER` |

Nada acima é segredo, e nada é credencial. Este pacote não tem segredo. Se você adicionar um depois (uma credencial de proxy, por exemplo), monte-o do cofre de segredos da plataforma e nunca o commite.

## Aplicar

Copie `deploy/kubernetes/examples/overlay` para um repositório privado, troque os placeholders e aponte `resources` para uma cópia fixada de `deploy/kubernetes/base`. Depois renderize primeiro.

```bash
kubectl kustomize <overlay-privado>
```

Aplique pelo pipeline da plataforma, ou à mão no cluster pretendido.

```bash
kubectl kustomize <overlay-privado> | kubectl apply -f -
```

O nome do `ConfigMap` ganha um sufixo de hash e o `Deployment` é reescrito para acompanhar, então mudar um valor reinicia o pod.

Depois do primeiro rollout, confira o portão de fora do cluster em todo host (o dos artefatos e o de admin): um pedido sem autenticação precisa ser redirecionado ao login ou receber `401`, nunca `200`. O `dumpsd` responde `GET /healthz` com `200` a qualquer pedido que chegue ao processo, antes da autenticação; quem restringe é o ingress e a `NetworkPolicy`. O ingress não precisa expô-lo.

## Probes

O probe do kubelet vem do nó, e se uma `NetworkPolicy` deixa passar o tráfego do nó depende do CNI, então confirme que o seu CNI deixa com a política ativa. A liveness probe é um `httpGet` em `/healthz`. Ela informa ao kubelet que o processo responde. Não informa que o volume está montado ou gravável, e um volume que se desanexa depois da partida continua devolvendo `200`. Um claim que não consegue ser vinculado ou montado deixa o pod em `Pending`, então esse caso aparece no status do pod e não na probe. Não há readiness probe de propósito: o mesmo endpoint afirmaria um estado de pronto que não consegue provar. Acompanhe o claim e os eventos do pod, e adicione uma checagem da plataforma se precisar de um sinal mais forte.

## Snapshots

A perda de dados é coberta por snapshots do claim, não por uma segunda réplica. Tire um snapshot antes de cada promoção do `dumpsd` e em um agendamento.

Um snapshot avulso:

```bash
kubectl apply -n <namespace> -f deploy/kubernetes/snapshot/volumesnapshot.yaml
```

Troque `example-snapshot-class` por uma `VolumeSnapshotClass` do driver do seu storage e mude o nome a cada snapshot. O agendamento é da plataforma, porque depende do driver e da nuvem: uma agenda de snapshot da camada de storage ou a política de backup da plataforma. Este pacote não traz um `CronJob`, porque ele precisaria de uma imagem com `kubectl` e de acesso de escrita à API, que o pod não tem de outra forma. Um snapshot de um pod em execução é consistente em caso de queda: o `dumpsd` ativa uma publicação com trocas atômicas, então o pior caso é uma publicação em andamento, não uma listagem quebrada.

## Teste de restauração

Rode isto antes de confiar nos snapshots, e de novo ao trocar a storage class ou o driver. Faça num namespace descartável, nunca sobre o claim em uso.

1. Copie `deploy/kubernetes/examples/restore` como um overlay do seu overlay privado, com o nome do snapshot e o namespace do teste.
2. Renderize e confira que o claim tem `dataSource` apontando para o snapshot.

```bash
kubectl kustomize <overlay-privado-de-restauracao>
```

3. Aplique no namespace descartável e espere o claim vincular e o pod rodar.
4. Pelo contêiner que serve `dumps/`, abra a home e um dump que você sabe que estava no snapshot. O claim restaurado tem os mesmos `dumps/`, `dumps-meta/` e listagem.
5. Apague o namespace descartável.

Para uma restauração real, escale o `Deployment` para `0`, apague o claim, aplique o overlay de restauração e escale de volta para `1`. O claim é imutável, então o `dataSource` só vale num claim novo.

## Estado da validação

Os manifestos renderizam com `kubectl kustomize`, e os argumentos do `Deployment` foram rodados contra um `dumpsd` compilado localmente (ele sobe, responde `/healthz` e recusa uma chamada de API sem autenticação). Nunca foram aplicados a um cluster, então as probes, a `NetworkPolicy`, o snapshot e a restauração estão sem teste em infraestrutura real. Trate o primeiro rollout como o teste.
