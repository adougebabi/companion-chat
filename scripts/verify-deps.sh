#!/bin/sh
set -eu

vite=apps/web/node_modules/.bin/vite
if [ ! -x "$vite" ]; then
  pm=${CADORA_PNPM_BIN:-}
  if [ -z "$pm" ]; then
    # 兼容尚未提供固定路径的验收环境。
    set -- "$HOME"/.local/share/pnpm/package-manager-store/v11/links/@pnpm/exe/11.0.7/*/node_modules/@pnpm/exe/pnpm
    pm=$1
  fi
  if [ ! -f "$pm" ] || [ ! -x "$pm" ]; then
    echo "缺少预置 pnpm 11.0.7：$pm" >&2
    exit 1
  fi
  version=$("$pm" --offline --version)
  if [ "$version" != 11.0.7 ]; then
    echo "需要 pnpm 11.0.7，实际为 $version：$pm" >&2
    exit 1
  fi
  "$pm" --offline install --frozen-lockfile --prod=false \
    --store-dir "${PNPM_STORE_DIR:-$HOME/.local/share/pnpm/store}"
fi

if [ ! -x "$vite" ]; then
  echo "安装后缺少可执行的 Vite：$vite" >&2
  exit 1
fi
"$vite" --version
