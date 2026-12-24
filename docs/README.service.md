# go-service-template

Say here in a sentence or two what this service does.

## Run it

```bash
make run
curl http://localhost:8080/v1/hello/Ada
```

You need Go. `make help` lists the other commands, and `make lint` needs [golangci-lint](https://golangci-lint.run/) 2.

## Settings

| Variable | Default | |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Where to listen |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `REQUEST_TIMEOUT` | `10s` | How long a request may take |
| `DRAIN_DELAY` | `5s` | How long to keep serving after SIGTERM |
| `SHUTDOWN_TIMEOUT` | `20s` | How long running requests then get to finish |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | | Where to send traces and metrics, with OTLP over HTTP. Empty: nowhere |

The other [`OTEL_*` variables](https://opentelemetry.io/docs/languages/sdk-configuration/) work as far as the Go SDK supports them.

`/livez` and `/readyz` are for the probes. Don't route them, or anything else you don't mean to publish, to the internet.

## Deploy it

Push the image to `ghcr.io/hellosyed/go-service-template`, then:

```bash
helm upgrade --install go-service-template charts/go-service-template --set image.tag=<tag>
```

[values.yaml](charts/go-service-template/values.yaml) explains the settings of the chart.
