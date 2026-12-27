# Changelog

## [0.6.1](https://github.com/Greyeye/tallyman/compare/v0.6.0...v0.6.1) (2026-12-27)


### Bug Fixes

* pass a candidate that is main itself ([f4f3afb](https://github.com/Greyeye/tallyman/commit/f4f3afb573e9dd08c3d25408a836c7e79d766a956424f7d7209203db3b8bde0a))
* pass a candidate that is main itself ([6251008](https://github.com/Greyeye/tallyman/commit/62510081912b46811a0972d754f83fe16f242264e29f58985ced50dca57d9f32))

## [0.6.0](https://github.com/Greyeye/tallyman/compare/v0.5.2...v0.6.0) (2026-12-27)


### Features

* count refused requests by reason ([7c7a025](https://github.com/Greyeye/tallyman/commit/7c7a025e6e151c9344be0a6dcb909cd5f45d85fef29fdea0c8e88b78cb8565b5))
* refuse requests that do not come from a running Kargo promotion ([43ef42e](https://github.com/Greyeye/tallyman/commit/43ef42e67635cbc413e6e14322774f1fabeafb3d0da9d4caf09da40361df7f49))
* refuse requests that do not come from a running Kargo promotion ([8b645d6](https://github.com/Greyeye/tallyman/commit/8b645d6c7e36c1692378e86df2f380faf5da8392a6b91f013704b78bb4aaa9d5))
* scan for secrets with Betterleaks instead of gitleaks ([03654d9](https://github.com/Greyeye/tallyman/commit/03654d9df6c8135c3a7cbb9b0f62e05693845e44023708b0429d7207b9f7046e))
* scan for secrets with Betterleaks instead of gitleaks ([3d2c328](https://github.com/Greyeye/tallyman/commit/3d2c32843fd4f14101acb1dca0ea1802576ab43d9584100ac6df8144b33b9f05))

## [0.5.2](https://github.com/Greyeye/tallyman/compare/v0.5.1...v0.5.2) (2026-12-27)


### Bug Fixes

* **deps:** update module google.golang.org/grpc to v1.86.0 ([2768bc5](https://github.com/Greyeye/tallyman/commit/2768bc5a9a9a2dabd4218c366b9ecffb90e26d58788184c81fcee4019b53aced))
* **deps:** update module google.golang.org/grpc to v1.86.0 ([c904ab2](https://github.com/Greyeye/tallyman/commit/c904ab230b6b4234df1951fcd2ff92ab91802381e03791fbb877aff0be667d28))

## [0.5.1](https://github.com/Greyeye/tallyman/compare/v0.5.0...v0.5.1) (2026-12-27)


### Bug Fixes

* **deps:** bump archive libraries past known vulnerabilities ([47c740f](https://github.com/Greyeye/tallyman/commit/47c740fdfbdaabfa4950ec813554e9742a29f32adb30f59f422aebe026918cb6))
* **deps:** bump archive libraries past known vulnerabilities ([904b26b](https://github.com/Greyeye/tallyman/commit/904b26b72f3682d40477fec70b3ee56259f216d531fa3b9470768a9f9d459015))

## [0.5.0](https://github.com/Greyeye/tallyman/compare/v0.4.0...v0.5.0) (2026-12-26)


### Features

* serve HTTPS from a mounted certificate, reloaded when it changes ([e0b6608](https://github.com/Greyeye/tallyman/commit/e0b660869f77a7d77243167a0131a2682e27b7b2ec0c30bcd57d52186ed5adbd))
* serve HTTPS from a mounted certificate, reloaded when it changes ([4e648e6](https://github.com/Greyeye/tallyman/commit/4e648e6c71f148da02cf74e60aecf86bfd3f430f6c651a4aaba03fca494acd38))


### Bug Fixes

* leave the TLS certificate to the deployer, not the chart ([c8ff733](https://github.com/Greyeye/tallyman/commit/c8ff7331688a0244c570f717a4aa2728b8400cce2501028f72b130508b2fa102))

## [0.4.0](https://github.com/Greyeye/tallyman/compare/v0.3.0...v0.4.0) (2026-12-26)


### Features

* read manifests from Argo CD over gRPC with its Go client ([ae7f8de](https://github.com/Greyeye/tallyman/commit/ae7f8dea8883320d61c93b0ae9006fcc5ea5a16b71f1fe61177a7ee2d14e24c6))

## [0.3.0](https://github.com/Greyeye/tallyman/compare/v0.2.0...v0.3.0) (2026-12-26)


### Features

* OpenTelemetry metrics, off unless OTEL_METRICS_EXPORTER is set ([f93772f](https://github.com/Greyeye/tallyman/commit/f93772fe7d8dbffaadf392d8693b7c22e108ffc652ce2acff2f8ee63163a5fc4))

## [0.2.0](https://github.com/Greyeye/tallyman/compare/v0.1.1...v0.2.0) (2026-12-26)


### Features

* explain review verdicts and return a markdown report ([f767738](https://github.com/Greyeye/tallyman/commit/f767738bc4a3b49ca513bfb9f9233ef7ec231e7deb5738243cb89ce97981192b))

## [0.1.1](https://github.com/Greyeye/tallyman/compare/v0.1.0...v0.1.1) (2026-12-25)


### Bug Fixes

* run as numeric user 65532 so runAsNonRoot can be verified ([888e8d7](https://github.com/Greyeye/tallyman/commit/888e8d79a32582a2315228e588eb207b0a403f55cbf3a19b3e3fafb538593f78))

## 0.1.0 (2026-12-25)


### Features

* first release ([deb051d](https://github.com/Greyeye/tallyman/commit/deb051d3a66081a9163ecc301d0abf9e538046c9cd69e9390d3949f5d9c8e711))
