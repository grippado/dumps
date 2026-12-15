# Kubernetes packaging

Manifests for one organization instance of `dumpsd` on Kubernetes, built with kustomize. They implement the storage and runtime surface of the [threat model](threat-model-org-pilot.md) (section 5) on top of the image from [container.md](container.md) and the `jwt` mode from [auth.md](auth.md).

Nothing in this repository belongs to an organization. Every hostname, issuer, audience, domain, group, registry, namespace and storage class in `deploy/kubernetes` is a placeholder such as `example.com`. Keep the real values in a private overlay in the organization's own repository and never copy them back here.

## Layout

| Path | What it is |
|------|------------|
| `deploy/kubernetes/base` | `Deployment`, `Service`, `PersistentVolumeClaim`, `ServiceAccount` and `NetworkPolicy`. Does not build into a working instance on its own: it needs the `dumps-config` `ConfigMap`, an image and a real ingress namespace selector |
| `deploy/kubernetes/snapshot` | A `VolumeSnapshot` of `dumps-data` |
| `deploy/kubernetes/components/restore-from-snapshot` | A kustomize component that makes the claim start from a `VolumeSnapshot` |
| `deploy/kubernetes/examples/overlay` | The private overlay, with placeholders: image by digest, the `ConfigMap`, role lists, the ingress namespace and the storage class |
| `deploy/kubernetes/examples/restore` | The example overlay plus the restore component, for the restore test |

## What the base does

- One replica with the `Recreate` strategy and a `ReadWriteOnce` claim (10Gi by default). `flock` protects one node, not a shared filesystem, and an overlapping rolling update would put two writers on the volume. Do not raise `replicas` and do not change the strategy.
- The pod runs as `65532` with a read-only root filesystem, `allowPrivilegeEscalation: false`, every capability dropped and the `RuntimeDefault` seccomp profile. The service account token is not mounted and service links are off. Only `/data` is writable.
- A `NetworkPolicy` selects the pod and allows ingress only from the namespace that runs the ingress controller, on the container port. It does not restrict egress: `dumpsd` has to reach the JWKS URL over HTTPS and your cluster may need DNS, so add an egress policy in the private overlay if the platform requires one.
- A liveness probe on `GET /healthz`. See [Probes](#probes).

## Decision: `--listen-any` with `--auth jwt`

[container.md](container.md) offers two ways to reach the listener. This package uses `--listen=0.0.0.0:8090 --listen-any` together with `--auth=jwt`, for these reasons:

- The sidecar pattern needs a proxy container and its configuration, which are the platform's and are not in this repository. A package that depends on a piece nobody here ships is not runnable.
- `jwt` makes `dumpsd` verify the signed token, `iss`, `aud`, `exp`, the `hd` claim and the roles on every API route. The check does not rely on the network, which is what the threat model asks for in section 2. The `NetworkPolicy` is a second layer, not the only one.
- The kubelet reaches `/healthz` on the pod IP directly, so no proxy has to forward it without login.

`--listen-any` is accepted only with a mode that verifies identity, so this package cannot be turned into `--auth none` or `tailscale` by mistake: the server refuses to start. If your platform already puts a proxy in the pod and you prefer the sidecar, drop `--listen` and `--listen-any` from `args` and keep `--auth=jwt`.

`--publish` is on, because a pod has no ssh. The server refuses to start when `--origin` has the same origin as `--base-url`, so the admin and publish host must differ from the artifact host. Nobody can publish or administer until you list people or groups with `--role-publisher` and `--role-admin`; the default grants no API role. Reading the dumps is not decided by `dumpsd` here: the container that serves `dumps/` and the platform gate decide it, and `--allow` does not apply to them.

## What this package does not include

- **The process that serves `dumps/`.** `dumpsd serve` answers only `/_dumps/api/*` and `/healthz`, and `--static` is allowed only with `--auth none`, or with `--auth jwt --serve-dumps`. Readers get the files from a second container that you add to the pod, mounting the same volume read-only. Its image and configuration are the platform's, and it must sit behind the same gate as every other route. With `--auth jwt --static --serve-dumps`, `dumpsd` can serve the artifacts itself and lets only the owner or an admin read each dump; sharing between people or groups does not exist yet. Without that flag, the gate for readers is the platform's, not `dumpsd`'s.
- **The `Ingress`, the gateway or the platform workload definition.** They belong to the platform. Section [Values the platform needs](#values-the-platform-needs) lists what they must provide.
- **The bar.** A fresh instance has no `dumps/_/dumps-bar.js` and the HTTPS publish does not write it. See [configuration.md](configuration.md).
- **Scheduled snapshots.** See [Snapshots](#snapshots).
- **CPU and memory requests and limits.** They were not measured, so the base sets none. Set them in the overlay, and keep the memory limit above the unpacked publish limit (`--publish-max-unpacked`, 256 MiB by default).

## Values the platform needs

Keep these in the private overlay.

| Value | Where it goes | Notes |
|-------|---------------|-------|
| Image repository and digest | `images` in the overlay | Deploy by digest, not by tag. The release workflow prints the digest |
| `DUMPS_BASE_URL` | `ConfigMap` | Public URL of the artifact host |
| `DUMPS_ADMIN_ORIGIN` | `ConfigMap` | Exact origin of the admin and publish host. Different from the base URL. It is compared as an exact string with the `Origin` header the browser sends (no trailing slash, scheme, host, case and port exactly the same), otherwise every `POST` answers `403` |
| `DUMPS_JWT_ISSUER`, `DUMPS_JWT_AUDIENCE`, `DUMPS_JWT_JWKS_URL` | `ConfigMap` | Must match the tokens your gateway forwards. Confirm them with the provider; the examples in [auth.md](auth.md) are not verified |
| `DUMPS_JWT_HEADER`, `DUMPS_JWT_ALG` | `ConfigMap` | The header that carries the token and the single accepted algorithm |
| `DUMPS_HD` | `ConfigMap` | The Google Workspace domain the `hd` claim must equal |
| `--role-publisher`, `--role-admin`, optionally `--allow` | `args` patch | Emails or `@group`, repeatable. `--allow` narrows only who may call the API routes; it does not protect the artifacts, which the platform container serves |
| Ingress namespace labels | `NetworkPolicy` patch | The base value is `REPLACE` and matches nothing, so a base applied by mistake denies all ingress |
| Storage class and size | `PersistentVolumeClaim` patch | The class must support `VolumeSnapshot` for the next section |
| Routing | platform `Ingress` or gateway | Both hosts reach the `Service` on port 80 (container port `http`), every route behind the gate, with the platform adding the token header named in `DUMPS_JWT_HEADER` |

Everything above is not secret, and none of it is a credential. There is no secret in this package. If you add one later (a proxy credential, for example), mount it from the platform's secret store and never commit it.

## Apply

Copy `deploy/kubernetes/examples/overlay` to a private repository, replace the placeholders and point `resources` at a pinned copy of `deploy/kubernetes/base`. Then render it first.

```bash
kubectl kustomize <private-overlay>
```

Apply it with your platform's pipeline, or by hand against the intended cluster.

```bash
kubectl kustomize <private-overlay> | kubectl apply -f -
```

The `ConfigMap` name gets a hash suffix and the `Deployment` is rewritten to match, so a change to a value rolls the pod.

After the first rollout, check the gate from outside the cluster against every host (the artifact host and the admin host): an unauthenticated request must be redirected to login or answered `401`, never `200`. `dumpsd` answers `GET /healthz` with `200` to any request that reaches the process, before authentication; what restricts it is the ingress and the `NetworkPolicy`. The ingress does not need to expose it.

## Probes

The kubelet probe comes from the node, and whether a `NetworkPolicy` lets node traffic through depends on the CNI, so confirm that your CNI does with the policy active. The liveness probe is `httpGet` on `/healthz`. It tells the kubelet that the process answers. It does not tell that the volume is mounted or writable, and a volume that detaches after the start still returns `200`. A claim that cannot be bound or mounted keeps the pod `Pending`, so that case is visible in the pod status and not in the probe. There is no readiness probe on purpose: the same endpoint would claim a readiness it cannot prove. Watch the claim and the pod events, and add a check from the platform if you need a stronger signal.

## Snapshots

Data loss is covered by snapshots of the claim, not by a second replica. Take a snapshot before every `dumpsd` promotion and on a schedule.

A one-off snapshot:

```bash
kubectl apply -n <namespace> -f deploy/kubernetes/snapshot/volumesnapshot.yaml
```

Replace `example-snapshot-class` with a `VolumeSnapshotClass` of your storage driver, and change the name for each snapshot. The schedule belongs to the platform, since it depends on the driver and the cloud: a snapshot schedule from the storage layer or the platform's backup policy. This package does not ship a `CronJob`, because it would need an image with `kubectl` and write access to the API, which the pod otherwise does not have. A snapshot of a running pod is crash-consistent: `dumpsd` activates a publish with atomic swaps, so the worst case is a publish that was in flight, not a broken listing.

## Restore test

Run this before relying on the snapshots, and again after changing the storage class or driver. Do it in a scratch namespace, never over the live claim.

1. Copy `deploy/kubernetes/examples/restore` as an overlay of your private overlay, with the snapshot name and namespace of the test.
2. Render it and check that the claim has `dataSource` pointing at the snapshot.

```bash
kubectl kustomize <private-restore-overlay>
```

3. Apply it in the scratch namespace, and wait for the claim to bind and the pod to run.
4. Through the container that serves `dumps/`, open the home and a dump you know was in the snapshot. The restored claim has the same `dumps/`, `dumps-meta/` and listing.
5. Delete the scratch namespace.

For a real restore, scale the `Deployment` to `0`, delete the claim, apply the restore overlay and scale back to `1`. The claim is immutable, so the `dataSource` only takes effect on a new claim.

## Validation status

The manifests render with `kubectl kustomize`, and the arguments in the `Deployment` were run against a locally built `dumpsd` (it starts, answers `/healthz` and refuses an unauthenticated API call). They were never applied to a cluster, so the probes, the `NetworkPolicy`, the snapshot and the restore are untested on real infrastructure. Treat the first rollout as the test.
