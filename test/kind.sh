#!/usr/bin/env bash
# Installs the image and the chart on a throwaway kind cluster, then restarts the
# deployment under load. Every request has to succeed.
# Needs the image go-service-template:dev, see `make image`.
set -euo pipefail
cd "$(dirname "$0")/.."

name=go-service-template
cluster=$name-test
node=kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
fortio=fortio/fortio:1.77.0@sha256:516a4d9369652532ce85c1a7bb7893478fb8deb8f984df01d0a7cd7bcc3afeec

# A kubeconfig of its own. Yours is never read or changed.
work=$(mktemp -d)
export KUBECONFIG=$work/kubeconfig
cleanup() {
  status=$?
  if [ "$status" -ne 0 ] && [ -s "$KUBECONFIG" ]; then
    kubectl get pods --output wide || true
    kubectl get events --field-selector type=Warning || true
    kubectl logs --selector "app.kubernetes.io/name=$name" --prefix --tail 30 || true
  fi
  kind delete cluster --name "$cluster" || true
  rm -rf "$work"
}
trap cleanup EXIT

kind create cluster --name "$cluster" --image "$node" --wait 2m
kind load docker-image "$name:dev" --name "$cluster"

helm install "$name" "charts/$name" --set "image.repository=$name" --set image.tag=dev --wait --timeout 2m
kubectl get deployment,pods,service,poddisruptionbudget
test "$(kubectl get poddisruptionbudget "$name" --output jsonpath='{.status.disruptionsAllowed}')" = 1

# Two clients, because they fail in different ways: one connects anew for every
# request, the other keeps its connections open.
load() { # load <pod> <keepalive>
  kubectl run "$1" --image "$fortio" --restart Never -- \
    load -c 4 -qps 100 -t 60s -stdclient "-keepalive=$2" -allow-initial-errors "http://$name/v1/hello/kind" >/dev/null
}
load new-connections false
load open-connections true
kubectl wait --for condition=Ready pod/new-connections pod/open-connections --timeout 2m

old=$(kubectl get pods --selector "app.kubernetes.io/name=$name" --output name)
kubectl rollout restart "deployment/$name"
kubectl rollout status "deployment/$name" --timeout 2m
# shellcheck disable=SC2086 # one argument for each pod
kubectl wait --for delete $old --timeout 1m
for pod in new-connections open-connections; do
  if [ "$(kubectl get pod "$pod" --output jsonpath='{.status.phase}')" != Running ]; then
    echo "FAILED: the load was over before the restart was, so this proves nothing" >&2
    exit 1
  fi
done

for pod in new-connections open-connections; do
  kubectl wait --for jsonpath='{.status.phase}'=Succeeded "pod/$pod" --timeout 2m
  codes=$(kubectl logs "$pod" | grep '^Code ')
  echo "$pod: $codes"
  if [ "$(wc -l <<<"$codes")" -ne 1 ] || [[ $codes != "Code 200 "* ]]; then
    echo "FAILED: requests were lost during the restart" >&2
    exit 1
  fi
done
echo "The restart lost no request."
