#!/usr/bin/env bash
# Lints the chart, checks what it renders against the Kubernetes schemas, and checks
# that it refuses bad values.
set -euo pipefail
cd "$(dirname "$0")/.."
chart=charts/go-service-template
# Without your Helm plugins, because some of them print into the output.
HELM_PLUGINS=$(mktemp -d)
export HELM_PLUGINS
trap 'rm -rf "$HELM_PLUGINS"' EXIT

render() { helm template demo "$chart" "$@"; }
validate() { kubeconform -strict -summary -kubernetes-version 1.36.0; }

helm lint --strict "$chart"
render | validate

everything=(
  --set replicas=3 --set image.digest="sha256:$(printf 'a%.0s' {1..64})"
  --set otel.endpoint=http://collector:4318 --set env.GREETING=hi --set-string env.NUMBER=1
  --set 'envFrom[0].secretRef.name=secret' --set 'imagePullSecrets[0].name=pull'
  --set podLabels.team=a --set podAnnotations.note=b --set nodeSelector.disk=ssd
  --set 'tolerations[0].operator=Exists' --set serviceAccount.annotations.role=c
)
render "${everything[@]}" | validate

expect() { # expect <text> <helm arguments>
  local text=$1
  shift
  render "$@" | grep -qF -- "$text" || { echo "FAILED: no '$text' with: $*" >&2; exit 1; }
}
expect 'terminationGracePeriodSeconds: 35'
expect 'terminationGracePeriodSeconds: 70' --set timeouts.drain=20 --set timeouts.shutdown=40
expect 'value: "http://collector:4318"' --set otel.endpoint=http://collector:4318

refuse() {
  if render "$@" >/dev/null 2>&1; then
    echo "FAILED: the chart took: $*" >&2
    exit 1
  fi
}
refuse --set replica=3                        # a typo
refuse --set logLevel=loud
refuse --set timeouts.request=30              # more than timeouts.shutdown
refuse --set env.DRAIN_DELAY=1s               # has a value of its own
refuse --set podDisruptionBudget.maxUnavailable=0
refuse --set otel.endpoint=collector:4318     # no scheme
echo "The chart is fine."
