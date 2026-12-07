#!/bin/bash
# Tusk Engine - Unix Auto-Installer (Linux/macOS)
# Usage: curl -fsSL --proto '=https' --tlsv1.2 https://tusk.sh/install.sh | bash

set -euo pipefail

REPO="tusk-framework/tusk-engine"
TUSK_HOME="$HOME/.tusk"
BIN_DIR="$TUSK_HOME/bin"

echo "--- Tusk Engine Auto-Installer ---"

mkdir -p "$BIN_DIR"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

# 1. Detect OS & Arch for GoReleaser archive names
UNAME_S="$(uname -s)"
case "$UNAME_S" in
    Linux)  G_OS="Linux" ;;
    Darwin) G_OS="Darwin" ;;
    *)
        echo "Error: Unsupported operating system: $UNAME_S" >&2
        exit 1
        ;;
esac

UNAME_M="$(uname -m)"
case "$UNAME_M" in
    x86_64|amd64)  G_ARCH="x86_64" ;;
    aarch64|arm64) G_ARCH="arm64" ;;
    *)
        echo "Error: Unsupported architecture: $UNAME_M" >&2
        exit 1
        ;;
esac

# 2. Resolve release tag (allow pinning via TUSK_VERSION)
VERSION="${TUSK_VERSION:-}"
if [ -z "$VERSION" ]; then
    VERSION="$(curl -fsSL --proto '=https' --tlsv1.2 "https://api.github.com/repos/${REPO}/releases/latest" \
        | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' \
        | head -n 1)"
fi

if [ -z "$VERSION" ]; then
    echo "Error: Unable to resolve latest Tusk Engine release version." >&2
    exit 1
fi

ARCHIVE_NAME="tusk_${G_OS}_${G_ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
ARCHIVE_PATH="$TMP_DIR/$ARCHIVE_NAME"
CHECKSUMS_PATH="$TMP_DIR/checksums.txt"

echo "Downloading Tusk Engine ${VERSION} (${ARCHIVE_NAME})..."
curl -fsSL --proto '=https' --tlsv1.2 -o "$ARCHIVE_PATH" "${BASE_URL}/${ARCHIVE_NAME}"
curl -fsSL --proto '=https' --tlsv1.2 -o "$CHECKSUMS_PATH" "${BASE_URL}/checksums.txt"

# 3. Verify SHA-256 checksum before extracting
EXPECTED_SHA="$(awk -v file="$ARCHIVE_NAME" '$2 == file || $2 == ("*" file) { print $1; exit }' "$CHECKSUMS_PATH")"
if [ -z "$EXPECTED_SHA" ]; then
    echo "Error: Checksum entry for ${ARCHIVE_NAME} not found in checksums.txt." >&2
    exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL_SHA="$(sha256sum "$ARCHIVE_PATH" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
    ACTUAL_SHA="$(shasum -a 256 "$ARCHIVE_PATH" | awk '{print $1}')"
else
    echo "Error: Neither sha256sum nor shasum is available to verify download integrity." >&2
    exit 1
fi

if [ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]; then
    echo "Error: SHA-256 verification failed for ${ARCHIVE_NAME}." >&2
    echo "  Expected: $EXPECTED_SHA" >&2
    echo "  Actual:   $ACTUAL_SHA" >&2
    exit 1
fi

echo "Checksum verified (${ACTUAL_SHA}). Extracting to ${BIN_DIR}..."
tar -xzf "$ARCHIVE_PATH" -C "$BIN_DIR"
chmod +x "$BIN_DIR/tusk"

# 4. Update PATH
SHELL_TYPE="$(basename "${SHELL:-sh}")"
case "$SHELL_TYPE" in
    bash) RC_FILE="$HOME/.bashrc" ;;
    zsh)  RC_FILE="$HOME/.zshrc" ;;
    *)    RC_FILE="$HOME/.profile" ;;
esac

if [ ! -f "$RC_FILE" ] || ! grep -q "$BIN_DIR" "$RC_FILE"; then
    echo "Adding Tusk to PATH in $RC_FILE..."
    echo "export PATH=\"\$PATH:$BIN_DIR\"" >> "$RC_FILE"
fi

echo ""
echo "Installation Complete!"
echo "Please run: source $RC_FILE"
echo "Next, provision the signed PHP, Composer, and RoadRunner toolchain:"
echo "  tusk setup --toolchain"
