#!/usr/bin/env bash
# Install helm when missing (e.g. go-builder CI image). No openssl required.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HELM_INSTALL_DIR="${HELM_INSTALL_DIR:-${CI_PROJECT_DIR:-$ROOT}/.ci/bin}"

if command -v helm >/dev/null 2>&1; then
  exit 0
fi

mkdir -p "$HELM_INSTALL_DIR"
HELM_VERSION="${HELM_VERSION:-v3.17.3}"
tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT

curl -fsSL "https://get.helm.sh/helm-${HELM_VERSION}-linux-amd64.tar.gz" -o "$tmpdir/helm.tgz"
tar -xzf "$tmpdir/helm.tgz" -C "$tmpdir"
install "$tmpdir/linux-amd64/helm" "$HELM_INSTALL_DIR/helm"
