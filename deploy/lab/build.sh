#!/bin/sh
# Builds DevTakeoff on Coditas Lab (usage: build.sh install|build|all). The lab has no Go runtime, so this script
# fetches a pinned, checksum-verified Go toolchain into the build cache
# ($HOME is kept between deploys, so only the first deploy downloads it).
set -eu

STEP="${1:-all}"   # install | build | all

GO_VERSION="${GO_VERSION:-1.23.6}"
case "$(uname -m)" in
  x86_64|amd64) GO_ARCH=amd64; GO_SHA256=9379441ea310de000f33a4dc767bd966e72ab2826270e038e78b2c53c2e7802d ;;
  aarch64|arm64) GO_ARCH=arm64; GO_SHA256=561c780e8f4a8955d32bf72e46af0b5ee5e0debe1e4633df9a03781878219202 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

GO_ROOT="$HOME/.cache/devtakeoff-go/go${GO_VERSION}-${GO_ARCH}"
if [ ! -x "$GO_ROOT/bin/go" ]; then
  echo "Downloading Go ${GO_VERSION} (${GO_ARCH})"
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL -o "$tmp/go.tgz" "https://go.dev/dl/go${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
  echo "${GO_SHA256}  $tmp/go.tgz" | sha256sum -c -
  mkdir -p "$tmp/x" "$(dirname "$GO_ROOT")"
  tar -xzf "$tmp/go.tgz" -C "$tmp/x"
  rm -rf "$GO_ROOT"
  mv "$tmp/x/go" "$GO_ROOT"
fi
export PATH="$GO_ROOT/bin:$PATH"
export GOTOOLCHAIN=local
export GOPATH="$HOME/.cache/devtakeoff-gopath"
export GOCACHE="$HOME/.cache/devtakeoff-gobuild"
go version


if [ "$STEP" = install ] || [ "$STEP" = all ]; then
  echo "Installing dashboard dependencies"
  (cd web && npm ci)
  echo "Downloading Go modules"
  go mod download
  # Team mode adds projects with `git clone`; say plainly in the deploy log if git is missing.
  if command -v git >/dev/null 2>&1; then
    echo "git found: $(git --version)"
  else
    echo "WARNING: git is not installed on this runtime: people can sign in but cannot add projects (GIT_UNAVAILABLE)." >&2
  fi
fi

if [ "$STEP" = build ] || [ "$STEP" = all ]; then
  echo "Building the dashboard"
  (cd web && npm run build)
  VERSION=$(printf '%s' "${LAB_COMMIT_SHA:-dev}" | cut -c1-12)
  LDFLAGS="-s -w -X main.version=$VERSION"
  echo "Building the server ($VERSION)"
  CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o bin/devtakeoff ./cmd/devtakeoff
  echo "Build complete: bin/devtakeoff"

  # Binaries users download from the demo (DEVTAKEOFF_RELEASE_DIR=release).
  echo "Building release binaries ($VERSION)"
  mkdir -p release
  rm -f release/devtakeoff_* release/SHA256SUMS
  for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
    os=${target%/*}
    arch=${target#*/}
    ext=
    if [ "$os" = windows ]; then ext=.exe; fi
    echo "  $os/$arch"
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o "release/devtakeoff_${os}_${arch}${ext}" ./cmd/devtakeoff
  done
  (cd release && sha256sum devtakeoff_* > SHA256SUMS)
  echo "Release binaries:"
  cat release/SHA256SUMS
fi
