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

## Layout

- `internal/diff` rule engine; `internal/git` go-git mirror; `internal/argo` Argo CD client;
  `internal/leak` gitleaks; `internal/validate` pipeline; `internal/server` HTTP.
- `deploy/chart/tallyman` Helm chart (to be published from `greyeyelabs/helm-charts`).
- `examples/` rules file and a draft Kargo PromotionTask.
