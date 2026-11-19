#!/usr/bin/env sh
# Instala Batuta desde la última release de GitHub (Linux/macOS).
# Uso: curl -fsSL https://raw.githubusercontent.com/Miguelas00/FusionIA/main/install.sh | sh
# Variables: BATUTA_VERSION=v0.3.0  BATUTA_BIN_DIR=~/.local/bin
set -eu
repo="Miguelas00/FusionIA"
dir="${BATUTA_BIN_DIR:-$HOME/.local/bin}"
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in linux|darwin) ;; *) echo "Sistema no soportado: $os" >&2; exit 1;; esac
case "$(uname -m)" in x86_64|amd64) arch=amd64;; aarch64|arm64) arch=arm64;;
  *) echo "Arquitectura no soportada: $(uname -m)" >&2; exit 1;; esac
ver="${BATUTA_VERSION:-}"
if [ -z "$ver" ]; then
  ver=$(curl -fsSL "https://api.github.com/repos/$repo/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1)
fi
[ -n "$ver" ] || { echo "No hay ninguna release publicada todavía." >&2; exit 1; }
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
file="batuta_${ver#v}_${os}_${arch}.tar.gz"
base="https://github.com/$repo/releases/download/$ver"
echo "Descargando Batuta $ver ($os/$arch)…"
curl -fsSL "$base/$file" -o "$tmp/$file"
curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"
( cd "$tmp" && grep " $file\$" checksums.txt | { sha256sum -c - 2>/dev/null || shasum -a 256 -c -; } >/dev/null ) \
  || { echo "La suma de comprobación no coincide. Abortando." >&2; exit 1; }
tar -xzf "$tmp/$file" -C "$tmp" batuta
mkdir -p "$dir"; install -m 755 "$tmp/batuta" "$dir/batuta"
echo "✓ Instalado en $dir/batuta"
case ":$PATH:" in *":$dir:"*) ;; *) echo "Añade $dir a tu PATH." ;; esac
echo "Necesitas 'claude' y/o 'agy' instalados y con sesión iniciada."
