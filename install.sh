#!/bin/sh
# ask CLI installer
# Usage: curl -fsSL https://raw.githubusercontent.com/reposwarm/ask-cli/main/install.sh | sh
#
# Installs the ask binary to /usr/local/bin (or ~/.local/bin if no sudo).
# Supports Linux and macOS, amd64 and arm64.
#
# The binary is checked against the release's SHA256SUMS file before it is
# installed. A missing SHA256SUMS or a mismatch stops the install.
#
# Environment:
#   ASK_VERSION      release tag to install, e.g. v0.2.12 (default: latest release)
#   ASK_INSTALL_DIR  install directory (default: /usr/local/bin, else ~/.local/bin)
#   ASK_DOWNLOAD_URL base URL for release assets
#                    (default: https://github.com/reposwarm/ask-cli/releases/download)

set -eu

REPO="reposwarm/ask-cli"
BINARY="ask"
INSTALL_DIR="${ASK_INSTALL_DIR:-/usr/local/bin}"
DOWNLOAD_URL="${ASK_DOWNLOAD_URL:-https://github.com/${REPO}/releases/download}"
VERSION="${ASK_VERSION:-}"

fail() {
  echo "❌ $*" >&2
  exit 1
}

# Detect OS
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$OS" in
  linux|darwin) ;;
  *) fail "Unsupported OS: $OS" ;;
esac

# Detect architecture
ARCH=$(uname -m)
case "$ARCH" in
  x86_64|amd64)  ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) fail "Unsupported architecture: $ARCH" ;;
esac

# Pick a SHA-256 tool
if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$1"; }
elif command -v shasum >/dev/null 2>&1; then
  sha256() { shasum -a 256 "$1"; }
else
  fail "Need sha256sum or shasum to verify the download."
fi

# Resolve the release tag
if [ -z "$VERSION" ]; then
  echo "🔍 Finding latest release..."
  # github.com/<repo>/releases/latest redirects to .../releases/tag/<tag>
  LATEST_URL=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest") \
    || fail "Could not find latest release. Check https://github.com/${REPO}/releases"
  VERSION="${LATEST_URL##*/}"
fi
case "$VERSION" in
  v[0-9]*) ;;
  *) fail "Not a release tag: '$VERSION'. Check https://github.com/${REPO}/releases" ;;
esac
case "$VERSION" in
  *[!0-9A-Za-z._-]*) fail "Not a release tag: '$VERSION'" ;;
esac
echo "📦 Version: ${VERSION}"

ASSET="${BINARY}-${OS}-${ARCH}"
BASE="${DOWNLOAD_URL}/${VERSION}"

TMPDIR=$(mktemp -d)
trap 'rm -rf "$TMPDIR"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
TMPFILE="${TMPDIR}/${ASSET}"

# Download the checksums, then the binary
echo "⬇️  Downloading ${BASE}/SHA256SUMS..."
curl -fsSL -o "${TMPDIR}/SHA256SUMS" "${BASE}/SHA256SUMS" \
  || fail "Could not download SHA256SUMS for ${VERSION}. Refusing to install an unverified binary."

echo "⬇️  Downloading ${BASE}/${ASSET}..."
curl -fsSL -o "$TMPFILE" "${BASE}/${ASSET}" \
  || fail "Download failed. Release ${VERSION} may not have a binary for ${OS}/${ARCH}. Check: https://github.com/${REPO}/releases/tag/${VERSION}"

# Verify: exactly one SHA256SUMS line must name this asset, and it must match.
EXPECTED=$(awk -v f="$ASSET" '$2 == f || $2 == "*" f { print $1 }' "${TMPDIR}/SHA256SUMS")
[ -n "$EXPECTED" ] || fail "SHA256SUMS has no entry for ${ASSET}. Refusing to install."
[ "$(printf '%s\n' "$EXPECTED" | wc -l | tr -d ' ')" = "1" ] || fail "SHA256SUMS has more than one entry for ${ASSET}. Refusing to install."
ACTUAL=$(sha256 "$TMPFILE" | awk '{ print $1 }')
EXPECTED=$(printf '%s' "$EXPECTED" | tr '[:upper:]' '[:lower:]')
[ "$ACTUAL" = "$EXPECTED" ] || fail "Checksum mismatch for ${ASSET} (expected ${EXPECTED}, got ${ACTUAL}). Refusing to install."
echo "🔒 Checksum OK"
chmod 755 "$TMPFILE"

# Install: stage next to the target, then rename over it, so an existing
# binary is replaced in one step and never left half-written.
SUDO=""
if [ -z "${ASK_INSTALL_DIR:-}" ] && [ ! -w "$INSTALL_DIR" ]; then
  if command -v sudo >/dev/null 2>&1; then
    echo "📁 Installing to ${INSTALL_DIR} (requires sudo)..."
    SUDO="sudo"
  else
    INSTALL_DIR="${HOME}/.local/bin"
  fi
fi
$SUDO mkdir -p "$INSTALL_DIR" || fail "Cannot create ${INSTALL_DIR}"
STAGED="${INSTALL_DIR}/.${BINARY}.new.$$"
if ! { $SUDO cp "$TMPFILE" "$STAGED" && $SUDO mv -f "$STAGED" "${INSTALL_DIR}/${BINARY}"; }; then
  $SUDO rm -f "$STAGED"
  fail "Could not install to ${INSTALL_DIR}/${BINARY}"
fi

echo ""
echo "✅ ask ${VERSION} installed to ${INSTALL_DIR}/${BINARY}"
case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo ""
    echo "⚠️  ${INSTALL_DIR} is not in your PATH. Add it with:"
    echo "   export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac
echo ""
echo "   Get started:"
echo "     ask setup                          # Set up local askbox"
echo "     ask \"how does auth work?\"           # Ask a question"
echo "     ask results list                   # Browse architecture docs"
echo ""
