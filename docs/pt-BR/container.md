# Rodando em contêiner

O `Dockerfile` na raiz do repo constrói o `dumpsd` numa imagem mínima: um binário estático (`CGO_ENABLED=0`, só biblioteca padrão) sobre uma base distroless `static`, as duas fixadas por digest. Ele roda com o usuário numérico `65532`, não tem shell e é pensada para rodar com sistema de arquivos raiz somente leitura. O `dumpsd` grava só sob `--root`, que é o volume `/data`.

A imagem sai para `linux/amd64` e `linux/arm64`. Uma pull request só constrói, sem publicar. Uma tag `vX.Y.Z` roda o `make check`, constrói de novo, publica em `ghcr.io/<owner>/dumps` e imprime o digest no resumo da execução. Implante por digest, não por tag.

## Alcançar o listener

O `dumpsd serve` escuta em loopback por padrão, e o loopback de um contêiner não é alcançável de fora do pod. Há dois caminhos, e o primeiro é o recomendado.

| Padrão | Quando | Como |
|--------|--------|------|
| Proxy sidecar (recomendado) | A plataforma já termina o login num proxy no pod | Um segundo contêiner no mesmo pod escuta no IP do pod e encaminha para `127.0.0.1:8090`. O `dumpsd` mantém o bind só em loopback e não muda |
| `--listen-any` | Você quer que o kubelet e o ingress alcancem o `dumpsd` direto | `--listen-any` permite um `--listen` ou `--admin-listen` fora do loopback, e só quando o `--auth` verifica identidade |

Os modos que verificam identidade ficam listados num único lugar do código (`identityAuthModes` em `server/listen.go`). Hoje são `access` e `jwt`. Com `none` ou `tailscale`, o `--listen-any` é recusado na partida, até em endereço de loopback, porque os dois modos confiam em qualquer pedido que chegue do loopback: atrás de um sidecar ou de um port forward todo pedido pareceria local e seria aceito. Não use esses dois modos atrás de um sidecar também. Use um modo que verifica identidade.

O `--listen-any` não muda mais nada. A API admin e o endpoint de publicação continuam exigindo o `Origin` exato, e o `--publish` continua recusando uma origem igual à URL base. O `--static` continua exigindo `--auth none`, ou `--auth jwt` com `--serve-dumps` (leitura por dono ou admin, veja [security.md](security.md)). Só a segunda forma pode se combinar com o `--listen-any`, e o proxy reverso precisa injetar o cabeçalho do JWT nas duas origens.

## Probes

O `GET /healthz` responde `200` com `ok` e é atendido antes do portão de auth, então não pede login e não traz versão, dump nem caminho. Ele responde só a `GET`, não lê nada do disco e nunca toca o `--root`. Ele é só um sinal de liveness: diz que o processo responde, não que o volume está montado ou gravável, então um volume desmontado ainda devolve `200`. Não é checagem de readiness, e o manifesto abaixo o usa só para liveness.

No modo `--static`, um `GET /healthz` exato é atendido pelo probe antes de qualquer busca de arquivo, então ele sombreia um dump de id `healthz`. Não use esse id ali.

O `--admin-listen` fora do `--static` é validado (loopback, a menos que `--listen-any`), mas ignorado: só o `--listen` é aberto.

No padrão sidecar o kubelet alcança o IP do pod, não o loopback, então o proxy precisa encaminhar `/healthz` (e só ele) sem login. Com o `--listen-any` o kubelet alcança o `dumpsd` direto.

A imagem não tem instrução `HEALTHCHECK`: não há shell nem binário cliente para executá-la. Quem usa Docker puro pode sondar o `/healthz` de fora.

## Manifesto recomendado

Uma réplica, estratégia de atualização `Recreate` e volume `ReadWriteOnce`: o `flock` protege um nó, não um sistema de arquivos de rede compartilhado, e uma atualização rolling sobreposta poria dois escritores no volume.

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: dumps
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app: dumps
  template:
    metadata:
      labels:
        app: dumps
    spec:
      automountServiceAccountToken: false
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        fsGroup: 65532
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: dumpsd
          image: ghcr.io/<owner>/dumps@sha256:<digest>
          args:
            - --base-url=https://dumps.example.com
            - --origin=https://admin.example.com
            - --auth=access
            - --team=team.example.com
            - --aud=<application-aud-tag>
          ports:
            - name: http
              containerPort: 8090
          livenessProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 20
            failureThreshold: 3
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: data
              mountPath: /data
        - name: proxy
          image: <imagem do proxy, fixada por digest>
      volumes:
        - name: data
          persistentVolumeClaim:
            claimName: dumps-data
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: dumps-data
spec:
  accessModes: [ReadWriteOnce]
  resources:
    requests:
      storage: 10Gi
```

Nesta forma o `dumpsd` mantém o `--listen 127.0.0.1:8090` padrão, a probe de liveness aponta para a porta `http` pelo IP do pod e por isso exige que o proxy encaminhe o `/healthz`, e o contêiner `proxy` é o que a sua plataforma usa para terminar o login (a configuração dele não faz parte deste repositório). Para dispensar o sidecar, acrescente `--listen=0.0.0.0:8090` e `--listen-any` aos `args`, mantenha `--auth=access` e deixe uma `NetworkPolicy` e o ingress decidirem quem alcança a porta: toda rota exceto `/healthz` continua verificando o token do Access, mas a porta passa a ser alcançável por qualquer coisa que roteie até o pod.

Construir e rodar a imagem à mão:

```bash
docker build --build-arg VERSION=dev -t dumpsd:local .
```

```bash
docker run --rm --read-only -v dumps-data:/data -p 127.0.0.1:8090:8090 dumpsd:local --base-url=https://dumps.example.com --origin=https://admin.example.com --auth=access --team=team.example.com --aud=tag --listen=0.0.0.0:8090 --listen-any
```

Um pacote kustomize pronto para este manifesto está descrito em [kubernetes.md](kubernetes.md).

A imagem não traz o CLI `dumps`. O [threat model](threat-model-org-pilot.md) recomenda publicar num contêiner pelo transporte HTTPS (`--publish`) com um modo que verifica identidade no listener da API; o servidor não impõe essa combinação.
