#!/usr/bin/env bash
# Turns a fresh copy of the template into your service.
#
#   scripts/rename.sh <module path> [image]
#   scripts/rename.sh github.com/you/orders
#   scripts/rename.sh git.example.com/shop/orders registry.example.com/shop/orders
#
# The service is named after the last part of the module path. The image defaults to
# ghcr.io/you/orders for a module on GitHub. Nothing is committed.
set -euo pipefail
cd "$(dirname "$0")/.."

old_name=go-service-template
old_module=github.com/hellosyed/$old_name
old_image=ghcr.io/hellosyed/$old_name

fail() {
  echo "rename: $*" >&2
  exit 1
}

module=${1:-}
image=${2:-}
[ -n "$module" ] || fail "say what your module is called, for example: make rename MODULE=github.com/you/orders"
[[ $module =~ ^[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)*$ ]] || fail "'$module' is not a module path"
name=${module##*/}
# Kubernetes, Helm, Docker and Go all have to accept the name. 40 characters leave room
# for the suffixes that Kubernetes adds.
[[ $name =~ ^[a-z]([a-z0-9-]*[a-z0-9])?$ ]] || fail "'$name' has to be lowercase letters, digits and hyphens, and start with a letter"
[ ${#name} -le 40 ] || fail "'$name' is longer than 40 characters"
[[ $name != *"$old_name"* ]] || fail "'$name' still contains the name of the template"

if [ -z "$image" ]; then
  [[ $module =~ ^github\.com/([^/]+)/[^/]+$ ]] || fail "say where the image goes, for example: IMAGE=registry.example.com/$name"
  image=$(tr '[:upper:]' '[:lower:]' <<<"ghcr.io/${BASH_REMATCH[1]}/$name")
fi
[[ $image =~ ^[a-z0-9.-]+(:[0-9]+)?(/[a-z0-9._-]+)+$ ]] || fail "'$image' is not an image name without a tag"

[ "$(git rev-parse --show-toplevel 2>/dev/null)" = "$(pwd -P)" ] || fail "run this in a git repository of its own (git init, git add, git commit)"
[ -z "$(git status --porcelain)" ] || fail "commit or stash your changes first, so that you can undo this"
grep -q "^module $old_module\$" go.mod || fail "this copy is renamed already"

# What is only about the template.
git rm --quiet scripts/rename.sh test/rename.sh docs/README.service.md CHANGELOG.md
git show HEAD:docs/README.service.md >README.md

git mv "cmd/$old_name" "cmd/$name"
git mv "charts/$old_name" "charts/$name"

git ls-files -z | while IFS= read -r -d '' file; do
  # Blocks between the two template markers go, with the blank lines before them, and the longest names are replaced first.
  OLD_MODULE=$old_module MODULE=$module OLD_IMAGE=$old_image IMAGE=$image OLD_NAME=$old_name NAME=$name \
    perl -0pi -e '
      s/\n+[^\n]*template:start.*?template:end[^\n]*(?=\n)//sg;
      s/\Q$ENV{OLD_MODULE}\E/$ENV{MODULE}/g;
      s/\Q$ENV{OLD_IMAGE}\E/$ENV{IMAGE}/g;
      s/\Q$ENV{OLD_NAME}\E/$ENV{NAME}/g;
    ' "$file"
done
perl -pi -e 's/ rename test-rename$//' Makefile

if git grep -n -i -E "$old_name|hellosyed|template:(start|end)"; then
  fail "the lines above still name the template"
fi

cat <<EOF
This is now $name:

  module  $module
  image   $image

Next:

  git diff HEAD                  look at what changed
  make lint test build           check that it works
  git add -A && git commit       keep it, or undo it with: git reset --hard

Then replace internal/hello with your own code, and check that LICENSE is the one you want.
EOF
