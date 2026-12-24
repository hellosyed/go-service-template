# Changelog

Notable changes are listed here, in the style of [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Copies made from the template don't get updates, so look here for what to carry over.

## [Unreleased]

### Added

- HTTP service with liveness and readiness checks, timeouts, and a shutdown that drains first.
- JSON logs with trace IDs, and OpenTelemetry traces and metrics.
- Image without root or a shell, for amd64 and arm64.
- Helm chart with probes, a disruption budget and a values schema.
- CI, with a restart under load on kind.
- `make rename`, which turns a copy into a new service.

[Unreleased]: https://github.com/hellosyed/go-service-template/commits/main
