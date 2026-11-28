#!/usr/bin/env bash
# sign-selfsigned.sh builds toolBox and signs it, and the window-capture
# helper, with a stable self-signed identity, so macOS's screen-recording (and
# accessibility) grant survives a rebuild. An ad-hoc signature pins the code to
# its cdhash, which changes on every build; TCC then treats the new build as a
# different app and forgets the permission. Signing with a real (self-signed)
# certificate gives a stable designated requirement, so the grant sticks.
#
#   scripts/sign-selfsigned.sh            # build + sign (creates the identity once)
#   scripts/sign-selfsigned.sh sign-only  # only re-sign an existing build
#
# It writes the identity to mygo.json's macos.signingIdentity, so plain
# `go tool mygo build` also signs with it afterwards.
set -euo pipefail

NAME="toolBox Local Signing"
IDENTITY_NAME="toolBox Self-Signed"
KEYCHAIN="$HOME/Library/Keychains/toolbox-signing.keychain-db"
KEYCHAIN_PASS="toolbox"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APP="$ROOT/build/darwin-arm64/toolBox.app"


# prepare_keychain unlocks the signing keychain, lets codesign use the key
# without a prompt, and keeps it in the search list — run on every build so no
# password dialog appears.
prepare_keychain() {
  [ -e "$KEYCHAIN" ] || return 0
  security unlock-keychain -p "$KEYCHAIN_PASS" "$KEYCHAIN" >/dev/null 2>&1 || true
  security set-key-partition-list -S apple-tool:,apple:,codesign: -k "$KEYCHAIN_PASS" "$KEYCHAIN" >/dev/null 2>&1 || true
  if ! security list-keychains -d user | tr -d '"' | grep -qx "$KEYCHAIN"; then
    security list-keychains -d user -s "$KEYCHAIN" $(security list-keychains -d user | tr -d '"') >/dev/null 2>&1 || true
  fi
}

# 1. Create the self-signed code-signing identity once, in its own keychain.
ensure_identity() {
  if security find-certificate -c "$IDENTITY_NAME" "$KEYCHAIN" >/dev/null 2>&1; then
    echo "identity already exists"
    return
  fi
  echo "creating self-signed identity: $IDENTITY_NAME"
  local tmp; tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' RETURN

  # A code-signing cert with the extended key usage codesign wants.
  cat > "$tmp/ext.cnf" <<'CNF'
[ req ]
distinguished_name = dn
x509_extensions = v3
prompt = no
[ dn ]
CN = toolBox Self-Signed
[ v3 ]
basicConstraints = critical, CA:false
keyUsage = critical, digitalSignature
extendedKeyUsage = critical, codeSigning
CNF

  openssl req -x509 -newkey rsa:2048 -nodes -days 3650 \
    -keyout "$tmp/key.pem" -out "$tmp/cert.pem" \
    -config "$tmp/ext.cnf" >/dev/null 2>&1
  # -legacy: openssl 3's default PBES2/AES p12 cannot be read by security import.
  openssl pkcs12 -export -legacy -inkey "$tmp/key.pem" -in "$tmp/cert.pem" \
    -out "$tmp/id.p12" -passout pass:"$KEYCHAIN_PASS" -name "$IDENTITY_NAME" >/dev/null 2>&1

  # It needs no keychain password prompts for this local tool.
  security create-keychain -p "$KEYCHAIN_PASS" "$KEYCHAIN" 2>/dev/null || true
  security unlock-keychain -p "$KEYCHAIN_PASS" "$KEYCHAIN"
  security import "$tmp/id.p12" -k "$KEYCHAIN" -P "$KEYCHAIN_PASS" \
    -T /usr/bin/codesign -T /usr/bin/security >/dev/null
  security set-key-partition-list -S apple-tool:,apple:,codesign: -k "$KEYCHAIN_PASS" "$KEYCHAIN" >/dev/null
  # Note: we do NOT add-trusted-cert, which needs an admin GUI prompt to hang
  # on. A self-signed cert in the (unlocked) keychain signs fine with
  # `codesign --sign <name> --keychain`; TCC keys on the cert, so the grant is
  # stable across rebuilds even though the cert is not a public trust anchor.
  # Keep the signing keychain searchable alongside login.
  security list-keychains -d user | sed 's/[" ]//g' > "$tmp/kc.txt" || true
  if ! grep -qx "$KEYCHAIN" "$tmp/kc.txt"; then
    security list-keychains -d user -s "$KEYCHAIN" $(security list-keychains -d user | tr -d '"') >/dev/null 2>&1 || true
  fi
  echo "identity created"
}

# Write the identity into mygo.json's macos.signingIdentity, so mygo build signs.
set_mygo_identity() {
  /usr/bin/python3 - "$ROOT/mygo.json" "$IDENTITY_NAME" <<'PY'
import json,sys
path,name=sys.argv[1],sys.argv[2]
d=json.load(open(path))
d.setdefault("macos",{})["signingIdentity"]=name
open(path,"w").write(json.dumps(d,indent=2,ensure_ascii=False)+"\n")
print("mygo.json: macos.signingIdentity =",name)
PY
}

# Sign one path with the identity, forcing the signature (deep for bundles).
sign_path() {
  local p="$1"
  [ -e "$p" ] || { echo "skip (missing): $p"; return; }
  security unlock-keychain -p "$KEYCHAIN_PASS" "$KEYCHAIN" >/dev/null 2>&1 || true
  codesign --force --deep --sign "$IDENTITY_NAME" --keychain "$KEYCHAIN" "$p"
  echo "signed: $p"
}

MODE="${1:-build}"

if [ "$MODE" = "build" ]; then
  ensure_identity
  prepare_keychain
  set_mygo_identity
  cd "$ROOT"
  export GOROOT="${GOROOT:-/opt/homebrew/Cellar/go/1.27.3/libexec}"
  export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
  export GOFLAGS="${GOFLAGS:--mod=mod}"
  # Build; mygo.json now names the identity, so mygo signs the app itself.
  go tool mygo build -skip-dmg
fi

# Keep the keychain ready so codesign never prompts.
prepare_keychain

# Always (re)sign the app with the identity, so it carries the stable
# designated requirement.
sign_path "$APP"
echo
echo "done. The screen-recording grant for toolBox now persists across rebuilds."
echo "If macOS still prompts once, allow toolBox in System Settings once more."
