#!/bin/sh
set -eu

# Fail closed: never expose an unauthenticated control plane on a container
# network by accident. Set OHP_ALLOW_NO_AUTH=1 only for an explicit isolated
# first-run onboarding deployment.
if [ -z "${OHP_ADMIN_KEY:-}" ] && [ "${OHP_ALLOW_NO_AUTH:-0}" != "1" ]; then
    echo "ERROR: OHP_ADMIN_KEY is required (set OHP_ALLOW_NO_AUTH=1 only for isolated onboarding)." >&2
    echo "Generate one with: openssl rand -hex 32" >&2
    exit 78
fi
case "${OHP_ADMIN_KEY:-}" in
    ohp_replace_with_strong_admin_key|replace_with_64_hex_chars_secret_key|change-me|changeme)
        echo "ERROR: placeholder secret detected in OHP_ADMIN_KEY; generate a real random key (openssl rand -hex 32)." >&2
        exit 78
        ;;
esac
case "${OHP_SECRET_KEY:-}" in
    replace_with_64_hex_chars_secret_key|replace_with_64_hex_chars_runner_secret)
        echo "ERROR: placeholder secret detected in OHP_SECRET_KEY; generate a real random key (openssl rand -hex 32)." >&2
        exit 78
        ;;
esac

KEY_PATH="${OHP_MASTER_SSH_KEY_PATH:-/etc/ohp/ssh/ohp_ed25519}"
PUB_PATH="${OHP_MASTER_SSH_PUBKEY_PATH:-${KEY_PATH}.pub}"
KNOWN_HOSTS="${OHP_MASTER_SSH_KNOWN_HOSTS:-/etc/ohp/ssh/known_hosts}"

KEY_DIR="$(dirname "$KEY_PATH")"
PUB_DIR="$(dirname "$PUB_PATH")"
KH_DIR="$(dirname "$KNOWN_HOSTS")"

mkdir -p "$KEY_DIR" "$PUB_DIR" "$KH_DIR"
if [ -w "$KEY_DIR" ]; then
    chmod 700 "$KEY_DIR" 2>/dev/null || true
fi

if [ ! -f "$KEY_PATH" ]; then
    ssh-keygen -q -t ed25519 -N "" -C "ohp-master" -f "$KEY_PATH"
    if [ "${KEY_PATH}.pub" != "$PUB_PATH" ] && [ -f "${KEY_PATH}.pub" ]; then
        mv -f "${KEY_PATH}.pub" "$PUB_PATH"
    fi
    chmod 600 "$KEY_PATH" 2>/dev/null || true
    chmod 644 "$PUB_PATH" 2>/dev/null || true
else
    # Never overwrite an existing master private key; only derive missing public key.
    if [ ! -f "$PUB_PATH" ]; then
        ssh-keygen -y -f "$KEY_PATH" > "$PUB_PATH"
        chmod 644 "$PUB_PATH" 2>/dev/null || true
    fi
fi

if [ ! -f "$KNOWN_HOSTS" ]; then
    touch "$KNOWN_HOSTS"
    chmod 600 "$KNOWN_HOSTS" 2>/dev/null || true
fi

exec "$@"
