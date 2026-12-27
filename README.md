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

Tallyman talks to Argo CD over gRPC, with Argo CD's own Go client, as the `argocd` CLI does.
`--argocd-url` is `https://host[:port]`, or `http://host[:port]` for a server running with
`--insecure`. gRPC needs HTTP/2 all the way to the API server: behind an ingress or proxy that
cannot pass it, add `--argocd-grpc-web`. `--argocd-insecure` skips TLS certificate checks.

### Serving HTTPS

`serve --tls-cert-file tls.crt --tls-key-file tls.key` serves HTTPS (TLS 1.2 or later) instead of
HTTP. The files are checked every 30 seconds and loaded again when they change, so a certificate
renewed in a mounted Secret is picked up without a restart; a pair that does not load (half
written) is ignored and the previous one kept.

In the chart, `tls.enabled: true` serves HTTPS on container port 8443 and Service port 443
(`https`), probes included, from the Secret `tls.secretName` (default `<release>-tls`, keys
`tls.crt` and `tls.key`). The chart does not create it: issue it however you like, e.g. a
cert-manager `Certificate` for `<release>.<namespace>.svc`.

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

Values that [Betterleaks](https://github.com/betterleaks/betterleaks) flags, including secrets inside base64, hex or URL-encoded text, are replaced with `[REDACTED]` everywhere, including `reasons` and `markdown`.

### Checking the Kargo promotion

The token only says the caller may use Tallyman. With `serve --kargo-verify` (chart:
`kargo.verify: true`), a request must also name the Kargo promotion it comes from:

```json
{"project": "httpbin", "promotion": "test.01mar9s9cw8ntvcdy5htze8csw.b49b74e", "candidate": "<sha>"}
```

Tallyman reads that Promotion through the Kubernetes API and refuses the request with HTTP 403
unless:

- the Promotion exists in the project's namespace, and is `Pending` or `Running`;
- it started less than `--kargo-max-age` ago (default `1h`);
- the candidate is the tip of the promotion's branch, `--kargo-branch` (default
  `candidate/{project}-{stage}/{promotion}`), and matches the commit the promotion recorded for
  that branch, when Kargo has written it yet.

The app comes from the promotion, `--kargo-app` (default `{project}-{stage}`), not from the
caller; an `app` in the request must match it. So a stolen token can only ask about a promotion
running at that moment, and gets the answer that promotion would get: not another app, another
project or an old commit.

Tallyman needs `get` on `promotions.kargo.akuity.io` in each project's namespace. The chart makes
a Role and RoleBinding for each name in `kargo.projects`, and mounts the ServiceAccount token
only when `kargo.verify` is on. Send 403 to Kargo's `failureExpression`, so a refused request
fails the promotion instead of being retried.

## Metrics

`serve` can export OpenTelemetry metrics. They are **off** unless `OTEL_METRICS_EXPORTER` names an
exporter, and use the standard `OTEL_*` variables:

| `OTEL_METRICS_EXPORTER` | |
|---|---|
| unset or `none` | off |
| `otlp` | push to `OTEL_EXPORTER_OTLP_ENDPOINT` (`OTEL_EXPORTER_OTLP_PROTOCOL`: `http/protobuf` or `grpc`) |
| `prometheus` | serve `/metrics` on `OTEL_EXPORTER_PROMETHEUS_HOST:OTEL_EXPORTER_PROMETHEUS_PORT` (default `localhost:9464`) |
| `console` | print to stdout, for debugging |

In the chart, set `metrics.exporter` (and `metrics.otlpEndpoint` for OTLP); `prometheus` also adds a
`metrics` port to the Service.

| Metric | Type | Attributes | |
|---|---|---|---|
| `tallyman.validations` | counter | `app`, `result` (`pass`, `review`, `error`) | Validations; `error` means no verdict (HTTP 502) |
| `tallyman.validation.duration` | histogram, s | `app`, `result` | Time from request to verdict |
| `tallyman.validations.active` | up-down counter | | Validations in progress |
| `tallyman.review.reasons` | counter | `app`, `reason` | Validations that needed review, by reason: `unexpected_change`, `object_added`, `object_removed`, `possible_secret`, `main_moved` |
| `tallyman.stage.duration` | histogram, s | `stage` | Time per stage: `git_sync`, `rules`, `render_base`, `render_candidate`, `compare`, `scan` |
| `tallyman.stage.errors` | counter | `stage` | Which stage failed when there was no verdict |
| `tallyman.changes.unexpected` | counter | `app`, `object.kind` | Changed fields that matched no ignore rule |
| `tallyman.changes.ignored` | counter | `rule` | Changed fields each ignore rule let through |
| `tallyman.secrets.excluded` | counter | `app` | Secret objects left out of the comparison |
| `tallyman.leaks.redacted` | counter | `app` | Changes whose values Betterleaks redacted |
| `tallyman.requests.refused` | counter | `reason` | Requests refused before any verdict, so not in `tallyman.validations`: `unauthorized` (401), `bad_request` (400), and with `--kargo-verify` (403) `promotion_not_found`, `project_not_allowed`, `promotion_finished`, `promotion_too_old`, `promotion_without_stage`, `commit_mismatch`, `app_mismatch`, `not_branch_tip` |
| `http.server.request.duration` | histogram, s | method, `http.route`, status | Requests to `/validate` and `/healthz` |
| `go.*` | | | Go runtime: memory, goroutines, GC |

Every metric carries `service.name` (`tallyman`), `service.version` and `service.instance.id` (the pod
name). Object names, field paths and commit ids are never attributes.

## Layout

- `internal/diff` rule engine; `internal/git` go-git mirror; `internal/argo` Argo CD client;
  `internal/leak` Betterleaks; `internal/kargo` promotion check; `internal/validate` pipeline;
  `internal/server` HTTP.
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

Each release also gets a CycloneDX SBOM of the published image per platform (`tallyman-<tag>-linux-amd64.cdx.json`
and `-arm64`), attached to the GitHub release. Unlike the source SBOM from the `security` workflow, these
include the distroless base image and the Go version the binary was built with. The amd64 SBOM is also
attested to the image in ghcr.io:

```sh
gh attestation verify oci://ghcr.io/greyeye/tallyman:v0.5.1 -R Greyeye/tallyman \
  --predicate-type https://cyclonedx.org/bom
```

To make them for an existing release: *Actions > release > Run workflow*, with the tag.

## Security scans

The `security` workflow runs on every push to `main`, on pull requests and weekly. It uploads SARIF to
*Security > Code scanning*, one category per tool:

- `golangci-lint`, configured in `.golangci.yml`. Lint errors also fail the job.
- `govulncheck`, which reports only vulnerabilities in code Tallyman actually calls.
- `trivy`, which reports every module with a known vulnerability, called or not. The same scan writes a
  CycloneDX SBOM, kept as the run's `sbom` artifact.

Run the linter locally with `golangci-lint run ./...`.

The `secrets` workflow scans the whole git history with Betterleaks on the same triggers and fails on any
finding, with a table in the run summary and the redacted report as an artifact. Known test values are listed
in `.betterleaksignore` as SHA-256 fingerprints, each with a reason. Locally:
`betterleaks git . --redact --ignore-file .betterleaksignore`.

## Dependency updates

Renovate (`renovate.json`) opens PRs on Monday mornings (UTC), for releases at least 7 days old. Security
fixes come straight away. Go module and base-image updates are committed as `fix(deps):`, so merging them
cuts a release. Updates to actions and CI tools, major versions included, come as one `chore(ci):` PR. Only direct Go modules are updated,
security fixes included; vulnerable indirect modules show up in code scanning and are bumped by hand. Argo CD updates get their own PR: copy
the `replace` block from Argo CD's `go.mod` at the new tag before merging, because Renovate leaves the
replaces alone.
