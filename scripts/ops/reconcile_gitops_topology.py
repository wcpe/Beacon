#!/usr/bin/env python3
"""Convert a mc-gitops BeaconTopology into a safe placement plan.

The default mode calls onboard_servers.sh in placement-only dry-run mode.
Only --apply submits the existing Beacon approval requests. Credentials stay in
the child script's environment or protected files. This adapter never writes
the Beacon database directly and never starts or stops Minecraft.
"""

from __future__ import annotations

import argparse
import os
from pathlib import Path
import subprocess
import sys
import tempfile

try:
    import yaml
except ImportError as exc:  # pragma: no cover
    raise SystemExit("PyYAML is required (install python3-yaml)") from exc

SENSITIVE = ("token", "password", "secret", "private", "credential")


def fail(message: str) -> None:
    raise SystemExit(f"ERROR: {message}")


def reject_secrets(value: object, path: str = "manifest") -> None:
    if isinstance(value, dict):
        for key, child in value.items():
            key_text = str(key).lower()
            if any(word in key_text for word in SENSITIVE):
                fail(f"{path}.{key}: topology manifest cannot contain credentials")
            reject_secrets(child, f"{path}.{key}")
    elif isinstance(value, list):
        for index, child in enumerate(value):
            reject_secrets(child, f"{path}[{index}]")


def load_manifest(path: Path) -> tuple[str, list[str]]:
    try:
        document = yaml.safe_load(path.read_text(encoding="utf-8")) or {}
    except OSError as exc:
        fail(f"cannot read {path}: {exc}")
    reject_secrets(document)
    if document.get("apiVersion") != "beacon.gitops/v1alpha1":
        fail("apiVersion must be beacon.gitops/v1alpha1")
    if document.get("kind") != "BeaconTopology":
        fail("kind must be BeaconTopology")
    spec = document.get("spec") or {}
    namespace = spec.get("namespace") or {}
    namespace_code = namespace.get("code")
    if not isinstance(namespace_code, str) or not namespace_code:
        fail("spec.namespace.code is required")
    servers = spec.get("servers")
    if not isinstance(servers, list) or not servers:
        fail("spec.servers must be a non-empty list")

    lines: list[str] = []
    seen: set[str] = set()
    for item in servers:
        if not isinstance(item, dict):
            fail("each spec.servers item must be an object")
        server_id = item.get("serverId")
        role = item.get("role")
        placement = item.get("placement") or {}
        if not isinstance(server_id, str) or not server_id:
            fail("each server requires serverId")
        if server_id in seen:
            fail(f"duplicate serverId: {server_id}")
        seen.add(server_id)
        if role not in ("proxy", "backend"):
            fail(f"{server_id}: role must be proxy or backend")
        if not isinstance(placement, dict):
            fail(f"{server_id}: placement must be an object")

        fields = [f"serverId={server_id}", f"role={role}"]
        for key in ("dir", "workdir", "addr"):
            value = item.get(key)
            if value:
                fields.append(f"{key}={value}")
        kind = placement.get("kind")
        if kind in ("bc_cluster", "zone"):
            target = placement.get("code") or placement.get("id")
            if not target:
                fail(f"{server_id}: {kind} placement needs code or id")
            fields.append(f"target={kind}:{target}")
        elif kind == "lobby_cluster":
            target = placement.get("id")
            if not target:
                fail(f"{server_id}: lobby_cluster placement needs id")
            fields.append(f"target=lobby_cluster:{target}")
        elif kind != "unassigned":
            fail(f"{server_id}: unsupported placement kind {kind!r}")
        if placement.get("defaultEntry"):
            if kind != "zone":
                fail(f"{server_id}: defaultEntry is only valid for zone placement")
            fields.append("default-entry")
        lines.append(" ".join(fields))
    return namespace_code, lines


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--manifest", required=True, type=Path)
    parser.add_argument("--onboard", type=Path, help="path to onboard_servers.sh")
    parser.add_argument("--endpoint", default=os.environ.get("BEACON_ENDPOINT"))
    parser.add_argument("--api-key-env")
    parser.add_argument("--api-key-file", type=Path)
    parser.add_argument("--admin-password-file", type=Path)
    parser.add_argument("--reason", default="GitOps topology reconcile")
    parser.add_argument("--apply", action="store_true", help="submit Beacon approval requests")
    args = parser.parse_args()

    onboard = args.onboard or Path(__file__).with_name("onboard_servers.sh")
    if not onboard.is_file():
        fail(f"onboard script not found: {onboard}")
    namespace, lines = load_manifest(args.manifest)
    endpoint = args.endpoint or "http://127.0.0.1:20020"

    with tempfile.TemporaryDirectory(prefix="beacon-gitops-") as temp_dir:
        manifest = Path(temp_dir) / "placement.manifest"
        manifest.write_text("\n".join(lines) + "\n", encoding="utf-8")
        manifest.chmod(0o600)
        command = [
            str(onboard), "--manifest", str(manifest), "--namespace", namespace,
            "--endpoint", endpoint, "--reason", args.reason, "--placement-only",
        ]
        if args.api_key_env:
            command.extend(["--api-key-env", args.api_key_env])
        if args.api_key_file:
            command.extend(["--api-key-file", str(args.api_key_file)])
        if args.admin_password_file:
            command.extend(["--admin-password-file", str(args.admin_password_file)])
        command.append("--apply" if args.apply else "--dry-run")
        return subprocess.call(command)


if __name__ == "__main__":
    sys.exit(main())
