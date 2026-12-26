# Tallyman

Kargo auto-promotion validator for Helm charts. Before Kargo promotes a new chart
version, Tallyman renders the app at the current `main` and at the candidate commit
through the Argo CD API, diffs the two, and answers `pass` or `review`.
See `plan/plan.md` for the design.

## Try it without a cluster

```sh
helm template x chart --version 1.0.0 > old.yaml
helm template x chart --version 1.0.1 > new.yaml
tallyman diff --base old.yaml --candidate new.yaml --rules examples/ignore-rules.yaml
```

## Against Argo CD

```sh
export TALLYMAN_ARGOCD_TOKEN=... TALLYMAN_GIT_TOKEN=...
tallyman validate --repo-url https://github.com/you/gitops --argocd-url https://argocd.example \
  --rules-path ignore-rules.yaml --app podinfo-test --candidate <40-char sha on candidate/*>
```

`serve` runs the HTTP service (`POST /validate`, header `X-Tallyman-Token`), with the same flags plus
`--listen` and `TALLYMAN_TOKEN`. Every flag can be set as `TALLYMAN_<FLAG>`.
A validator failure returns HTTP 502, never a verdict.

The response (`POST /validate` body `{"app": "...", "candidate": "<sha>"}`):

| Field | |
|---|---|
| `result` | `pass` or `review` |
| `reasons` | Why a review is needed, one line each, e.g. `Deployment/ns/app spec.replicas: 1 → 2`. Empty on pass. |
| `added`, `removed` | Objects only in the candidate, or only on main |
| `diff` | Changes that match no ignore rule: `object`, `path`, `old`, `new` |
| `ignored` | Changes that matched a rule, with the `rule` |
| `excluded` | Secrets, listed by name and never compared |
| `markdown` | All of the above for people, e.g. as a PR description |

Values that gitleaks flags are replaced with `[REDACTED]` everywhere, including `reasons` and `markdown`.

## Layout

- `internal/diff` rule engine; `internal/git` go-git mirror; `internal/argo` Argo CD client;
  `internal/leak` gitleaks; `internal/validate` pipeline; `internal/server` HTTP.
- `deploy/chart/tallyman` Helm chart. A release publishes the image `ghcr.io/greyeye/tallyman:vX.Y.Z`
  and the chart `oci://ghcr.io/greyeye/charts/tallyman` version `X.Y.Z`.
- `examples/` rules file and a draft Kargo PromotionTask.

## Using the chart from another repo

```yaml
# Argo CD Application source
source:
  repoURL: ghcr.io/greyeye/charts      # OCI: no oci:// prefix in Argo CD
  chart: tallyman
  targetRevision: 0.1.0
  helm:
    valuesObject:
      config: {repoURL: https://github.com/Greyeye/k3s-homelab.git}
```

The packages are private by default. Either make them public (GitHub: Packages > tallyman > Package settings),
or give Argo CD a read-only token with `read:packages` as an OCI repository credential.

## Releases

Commits to `main` use [conventional commits](https://www.conventionalcommits.org) (`feat:`, `fix:`, `feat!:`).
`release-please` keeps a release PR open; merging it creates the tag and GitHub release, then the
`release` workflow publishes the image and the chart. Commits without a `feat:` or `fix:` prefix do not
trigger a release. Needs the repo setting *Actions > General > Allow GitHub Actions to create and approve
pull requests*.
