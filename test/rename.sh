#!/usr/bin/env bash
# Renames copies of the last commit in a temporary folder. One is then built, linted and
# tested. If RENAMED_COPY is set, that copy is left there for more checks.
set -euo pipefail
cd "$(dirname "$0")/.."
source=$PWD
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

copy() { # copy <folder>: a repository with one commit, as GitHub makes from a template
  mkdir -p "$1"
  git -C "$source" archive HEAD | tar -x -C "$1"
  git -C "$1" init --quiet
  git -C "$1" add --all
  git -C "$1" -c user.name=test -c user.email=test@example.com -c commit.gpgsign=false commit --quiet --message "Initial commit"
}

copy "$work/refuse"
cd "$work/refuse"
refuse() {
  if scripts/rename.sh "$@" >/dev/null 2>&1; then
    echo "FAILED: rename.sh took: $*" >&2
    exit 1
  fi
  test -z "$(git status --porcelain)" || { echo "FAILED: rename.sh changed files before it refused: $*" >&2; exit 1; }
}
refuse
refuse github.com/acme/Orders
refuse github.com/acme/orders_api
refuse github.com/acme/orders-
refuse github.com/acme/my-go-service-template
refuse 'github.com/acme/orders;id'
refuse "github.com/acme/$(printf 'a%.0s' {1..41})"
refuse git.example.com/shop/orders                                # no image
refuse github.com/acme/orders registry.example.com/orders:v1      # an image with a tag
echo change >>README.md
if scripts/rename.sh github.com/acme/orders >/dev/null 2>&1; then
  echo "FAILED: rename.sh ran over changes that are not committed" >&2
  exit 1
fi

copy "$work/elsewhere"
cd "$work/elsewhere"
make --no-print-directory rename MODULE=git.example.com/shop/billing-api IMAGE=registry.example.com:5000/shop/billing-api >/dev/null
grep -q '^module git.example.com/shop/billing-api$' go.mod
grep -q 'repository: registry.example.com:5000/shop/billing-api$' charts/billing-api/values.yaml
go build ./...

target=${RENAMED_COPY:-$work/orders}
copy "$target"
cd "$target"
make --no-print-directory rename MODULE=github.com/Acme/orders
grep -q 'repository: ghcr.io/acme/orders$' charts/orders/values.yaml
git diff --check HEAD # for example a blank line where a template block was
make -j3 lint test build
test -x bin/orders
helm lint --strict charts/orders
make help
echo "A renamed copy works."
