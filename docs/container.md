# Running in a container

The `Dockerfile` at the repo root builds `dumpsd` into a minimal image: a static binary (`CGO_ENABLED=0`, standard library only) on a distroless `static` base, both pinned by digest. It runs as the numeric user `65532`, has no shell and is meant to run with a read-only root filesystem. `dumpsd` writes only under `--root`, which is the `/data` volume.

The image is built for `linux/amd64` and `linux/arm64`. A pull request only builds it, without pushing. A `vX.Y.Z` tag runs `make check`, builds again, pushes to `ghcr.io/<owner>/dumps` and prints the digest in the run summary. Deploy by digest, not by tag.

## Reaching the listener

`dumpsd serve` listens on loopback by default, and a container's loopback is not reachable from outside the pod. There are two ways out, and the first is the recommended one.

| Pattern | When | How |
|---------|------|-----|
| Sidecar proxy (recommended) | The platform already terminates login at a proxy in the pod | A second container in the same pod listens on the pod IP and forwards to `127.0.0.1:8090`. `dumpsd` keeps its loopback-only bind and does not change |
| `--listen-any` | You want the kubelet and the ingress to reach `dumpsd` directly | `--listen-any` allows a non-loopback `--listen` or `--admin-listen`, and only when `--auth` verifies identity |

The modes that verify identity are listed in one place in the code (`identityAuthModes` in `server/listen.go`). Today that is `access` and `jwt`. With `none` or `tailscale`, `--listen-any` is refused at startup, even on a loopback address, because both modes trust any request that arrives from loopback: behind a sidecar or a port forward every request would look local and be accepted. Do not use these two modes behind a sidecar either. Use an identity-verifying mode.

`--listen-any` does not change anything else. The admin API and the publish endpoint still need the exact `Origin`, and `--publish` still refuses an origin equal to the base URL. `--static` still requires `--auth none`, or `--auth jwt` with `--serve-dumps` (owner-or-admin reads, see [security.md](security.md)). Only the second form can be combined with `--listen-any`, and the reverse proxy must inject the JWT header on both origins.

## Probes

`GET /healthz` answers `200` with `ok` and is answered before the auth gate, so it needs no login and carries no version, dump or path. It answers only `GET`, reads nothing from disk and never touches `--root`. It is a liveness signal only: it says the process answers, not that the volume is mounted or writable, so a detached volume still returns `200`. It is not a readiness check, and the manifest below uses it for liveness only.

In `--static` mode an exact `GET /healthz` is answered by the probe before any file lookup, so it shadows a dump whose id is `healthz`. Do not use that id there.

`--admin-listen` outside `--static` is validated (loopback unless `--listen-any`) but ignored: only `--listen` is bound.

With the sidecar pattern the kubelet reaches the pod IP, not loopback, so the proxy has to forward `/healthz` (and only it) without login. With `--listen-any` the kubelet reaches `dumpsd` directly.

The image has no `HEALTHCHECK` instruction: it has no shell and no client binary to run one. Plain Docker users can probe `/healthz` from outside.

## Recommended manifest

One replica, `Recreate` update strategy and a `ReadWriteOnce` volume: `flock` protects one node, not a shared network filesystem, and an overlapping rolling update would put two writers on the volume.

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
          image: <proxy image, pinned by digest>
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

In this form `dumpsd` keeps the default `--listen 127.0.0.1:8090`, the liveness probe targets the `http` port through the pod IP and therefore needs the proxy to forward `/healthz`, and the proxy container is whatever your platform uses to terminate login (its configuration is not part of this repository). To drop the sidecar, add `--listen=0.0.0.0:8090` and `--listen-any` to `args`, keep `--auth=access`, and let a `NetworkPolicy` and the ingress decide who reaches the port: every route except `/healthz` still verifies the Access token, but the port is then reachable by anything that can route to the pod.

Build and run the image by hand:

```bash
docker build --build-arg VERSION=dev -t dumpsd:local .
```

```bash
docker run --rm --read-only -v dumps-data:/data -p 127.0.0.1:8090:8090 dumpsd:local --base-url=https://dumps.example.com --origin=https://admin.example.com --auth=access --team=team.example.com --aud=tag --listen=0.0.0.0:8090 --listen-any
```

A ready-made kustomize package for this manifest is described in [kubernetes.md](kubernetes.md).

The image does not carry the `dumps` CLI. The [threat model](threat-model-org-pilot.md) recommends publishing into a container over the HTTPS transport (`--publish`) with an identity-verifying mode on the API listener; the server does not enforce that combination.
