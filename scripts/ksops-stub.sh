#!/usr/bin/env bash
# CI stand-in for the ksops exec plugin. Install it on PATH as `ksops` (a symlink) so that
# `kustomize build --enable-alpha-plugins --enable-exec deploy/argocd` renders without age keys.
# It emits the Secrets of deploy/argocd/secrets.sops.yaml with the sops metadata removed and
# every ENC[...] value replaced by `placeholder`. Values are never decrypted.
set -euo pipefail

root="$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/.." && pwd)"
secrets="$root/deploy/argocd/secrets.sops.yaml"

# kustomize writes the function's ResourceList to stdin; the stub ignores it.
cat >/dev/null

printf 'apiVersion: config.kubernetes.io/v1\nkind: ResourceList\nitems:\n'
awk '
  function flush() {
    if (n > 0) {
      for (i = 1; i <= n; i++) print (i == 1 ? "  - " : "    ") lines[i]
    }
    n = 0
    skip = 0
  }
  /^---/ { flush(); next }
  /^sops:/ { skip = 1; next }
  /^[^ ]/ { skip = 0 }
  skip { next }
  /^[[:space:]]*$/ { next }
  {
    gsub(/ENC\[[^]]*\]/, "placeholder")
    lines[++n] = $0
  }
  END { flush() }
' "$secrets"
