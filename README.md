# go-service-template

[![CI](https://github.com/hellosyed/go-service-template/actions/workflows/ci.yml/badge.svg)](https://github.com/hellosyed/go-service-template/actions/workflows/ci.yml)

A template for small HTTP services in Go that run on Kubernetes. It has the parts every service needs and nobody wants to write again: health checks, a shutdown that loses no requests, logs with trace IDs, OpenTelemetry, an image, a Helm chart and CI. It uses the standard library for everything but OpenTelemetry.

## Start a service

Press **Use this template** on GitHub and clone your new repository. Then, with Go, Git, Make and Perl installed:

```bash
make rename MODULE=github.com/you/orders
make test build
git add -A && git commit -m "Rename the template"
```

That renames the module, the command, the chart and the image, puts a README for your service in place of this one, and removes what is only about the template. If your code is not on GitHub, add `IMAGE=registry.example.com/orders`.

Then replace [internal/hello](internal/hello/hello.go) with your own code, and add your readiness checks in [main.go](cmd/go-service-template/main.go).

## Try it first

```console
$ make run
$ curl localhost:8080/v1/hello/Ada
{"message":"Hello, Ada!"}
```

The log line of that request, with some fields left out:

```json
{"level":"INFO","msg":"request","service":"go-service-template","method":"GET","route":"GET /v1/hello/{name}","status":200,"duration_ms":0.053,"trace_id":"3ffbd7bff6c482d14403708d843d1b8a","span_id":"46cc4197d38f3fd5"}
```

## The opinions

**Service**

- **Liveness checks nothing but the process.** A restart doesn't repair a database. `/livez` answers as long as the process can.
- **Readiness is for what this instance needs.** `/readyz` runs your checks and says which one failed; the reason goes to the log only. Leave out what all instances share, or one outage takes every pod out of the load balancer.
- **Drain, then stop.** On SIGTERM the service turns unready but serves for 5 more seconds, because new requests still arrive while load balancers catch up. Then it closes the port and lets running requests finish. CI restarts the deployment under load and fails if one request is lost. With the delay set to 0, the same test lost 46 of 6,000.
- **Everything has a timeout.** Reading, handling, writing, idling and shutting down. The service won't start if shutdown gets less time than a request.
- **Settings come from the environment**, are read once, and are checked at the start. All mistakes are reported together. There is no config library and no config file.
- **One port.** A readiness check on a port of its own can pass while the real port is stuck. Don't route `/livez` and `/readyz` to the internet.

**Logs, traces and metrics**

- **JSON logs with `slog`, to stdout.** Lines logged with the context of a request have its trace ID, whether or not there is a collector. Requests are logged by route, probes aren't logged.
- **OpenTelemetry sends nothing until you set `OTEL_EXPORTER_OTLP_ENDPOINT`.** The SDK's own default is to try localhost. If the collector is down you get warnings in the log, and requests go on as normal.
- **OTLP over HTTP only**, on port 4318. Setting gRPC stops the service at the start instead of failing quietly.

**Image and chart**

- **Distroless, static, and not root.** There is no shell to break into, or to debug with: use `kubectl debug`. Base images are pinned by digest and Dependabot updates them.
- **The pod can do little.** Its root filesystem is read-only, and it has no capabilities and no service account token.
- **A memory limit but no CPU limit.** A CPU limit slows requests down even on an idle node.
- **The grace period is computed** from the drain and shutdown times, so they can't drift apart.
- **The disruption budget uses `maxUnavailable`.** `minAvailable: 1` with one replica blocks node drains.
- **The values have a schema**, so a typo is an error and not a setting that does nothing.

## Settings

| Variable | Default | |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Where to listen |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `REQUEST_TIMEOUT` | `10s` | How long a request may take |
| `DRAIN_DELAY` | `5s` | How long to keep serving after SIGTERM |
| `SHUTDOWN_TIMEOUT` | `20s` | How long running requests then get to finish |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | | Where to send traces and metrics |

The other [`OTEL_*` variables](https://opentelemetry.io/docs/languages/sdk-configuration/) work as far as the Go SDK supports them. In the chart, use [values.yaml](charts/go-service-template/values.yaml).

## Left out on purpose

- **A database, a queue, authentication, gRPC.** Services differ most here, and it is easier to add one than to remove the wrong one.
- **A router or framework.** `net/http` matches methods and path parameters.
- **A `/metrics` endpoint.** Metrics are pushed with OTLP. To have Prometheus scrape them, add the OpenTelemetry Prometheus exporter.
- **Logs over OTLP.** Whatever collects stdout from your other pods can collect these.
- **Ingress, autoscaling and network policies.** They depend on your cluster.
- **Publishing the image and the chart.** CI builds both but pushes nothing: the registry, tags and signing are yours to choose.
- **An image scanner.** The image holds one Go binary, and `govulncheck` covers that.

## Limits

- A copy gets no updates from the template. The [changelog](CHANGELOG.md) says what changed.
- A request that takes longer than `REQUEST_TIMEOUT` has its context cancelled, and the connection is cut 5 seconds later. Long streams and WebSockets need another setting.
- The drain delay is a guess about how fast your load balancer is. Some cloud load balancers need more than 5 seconds.

## Alternatives

- [podinfo](https://github.com/stefanprodan/podinfo) shows far more, such as gRPC, Redis and JWT, and is a better demo app. It isn't meant to be renamed into your service.
- [go-blueprint](https://github.com/Melkeydev/go-blueprint) generates a project around the web framework and database you pick. Choose it if you want those choices; it is less about running on Kubernetes.
- [go-start](https://github.com/michaelpeterswa/go-start) is a similar template with a local Grafana stack and no Helm chart.

What this one adds is that CI proves the two things that tend to break: a renamed copy builds and passes its tests, and a restart loses no requests.

## Working on the template

`make help` lists the commands. You need Go 1.27, [golangci-lint](https://golangci-lint.run/) 2 and, for `make chart`, Helm and [kubeconform](https://github.com/yannh/kubeconform). `make image` needs Docker with BuildKit, and `make kind` also needs [kind](https://kind.sigs.k8s.io/) and about 3 minutes.

Lines between `template:start` and `template:end` are removed from renamed copies.

## License

[Apache-2.0](LICENSE)
