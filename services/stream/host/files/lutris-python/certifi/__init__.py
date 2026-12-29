"""Minimal certifi replacement backed by the system CA bundle."""

from pathlib import Path

_CA_BUNDLES = (
    "/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem",
    "/etc/ssl/certs/ca-certificates.crt",
    "/etc/ssl/cert.pem",
)


def where() -> str:
    for candidate in _CA_BUNDLES:
        if Path(candidate).is_file():
            return candidate
    return _CA_BUNDLES[0]


def contents() -> str:
    try:
        return Path(where()).read_text(encoding="utf-8")
    except OSError:
        return ""
