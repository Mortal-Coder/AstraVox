"""Build the two Windows archives, using only an explicit list of files."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "dist" / "release"
SEMVER = r"(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)"


def sha(data):
    return hashlib.sha256(data).hexdigest()


def checksums(items):
    return "".join(f"{sha(data)}  {name}\r\n" for name, data in items.items()).encode()


def package(role, version, binary, readme, extras):
    name = f"Duo-{role}"
    exe = "Duo.exe" if role == "Client" else "DuoServer.exe"
    files = {exe: binary, **extras}
    files["SHA256SUMS.txt"] = checksums(files)
    files["README.txt"] = (ROOT / readme).read_text("utf-8").replace("\n", "\r\n").encode("utf-8-sig")
    files["THIRD-PARTY.txt"] = (ROOT / "THIRD-PARTY.txt").read_bytes()
    output = OUT / f"{name}-v{version}-Win64.zip"
    with zipfile.ZipFile(output, "w") as archive:
        for path, data in files.items():
            info = zipfile.ZipInfo(f"{name}/{path}", (2026, 1, 1, 0, 0, 0))
            info.create_system = 3
            info.external_attr = 0o100644 << 16
            archive.writestr(info, data, zipfile.ZIP_DEFLATED, compresslevel=9)
    with zipfile.ZipFile(output) as archive:
        if archive.testzip() is not None:
            raise RuntimeError(f"Corrupt archive: {output.name}")
    return output


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--tag", help="Require an exact match with the release version")
    args = parser.parse_args()
    meta = json.loads((ROOT / "release.json").read_text("utf-8"))
    for key in ("version", "client", "server"):
        if not re.fullmatch(SEMVER, meta[key], re.ASCII):
            raise SystemExit(f"Invalid version for {key}")
    for role in ("client", "server"):
        if tuple(map(int, meta[role].split("."))) > tuple(map(int, meta["version"].split("."))):
            raise SystemExit(f"{role} version exceeds release version")
    tag = "v" + meta["version"]
    if args.tag is not None and args.tag != tag:
        raise SystemExit(f"Tag mismatch: expected {tag}, got {args.tag}")
    notes = ROOT / "releases" / (tag + ".md")
    if not notes.is_file() or not notes.read_text("utf-8").strip():
        raise SystemExit("Missing release notes")
    loader = (ROOT / "runtime/WebView2Loader.dll").read_bytes()
    if sha(loader) != meta["loader_sha256"]:
        raise SystemExit("Unexpected WebView2Loader.dll hash")
    OUT.mkdir(parents=True, exist_ok=True)
    # Exclude all old releases from the output directory to avoid stale uploads.
    if any(OUT.iterdir()):
        raise SystemExit("Output is not empty. Move dist/release to an archive before packaging.")
    env = dict(os.environ, GOOS="windows", GOARCH="amd64", CGO_ENABLED="0", GOAMD64="v1")
    artifacts = {}
    with tempfile.TemporaryDirectory() as tmp:
        for role, readme in [("Client", "CLIENT.md"), ("Server", "SERVER.md")]:
            flags = "-s -w" + (" -H=windowsgui" if role == "Client" else "")
            exe = Path(tmp) / (role + ".exe")
            subprocess.run(["go", "build", "-mod=readonly", "-buildvcs=false", "-trimpath",
                            "-ldflags=" + flags, "-o", str(exe), "./cmd/" + role.lower()],
                           cwd=ROOT, env=env, check=True)
            extras = {"WebView2Loader.dll": loader} if role == "Client" else {}
            if role == "Server":
                for action in ("install", "uninstall", "start", "stop", "restart", "upgrade"):
                    name = action + ".bat"
                    extras[name] = (ROOT / "scripts/server" / name).read_text("ascii").replace("\n", "\r\n").encode("ascii")
            archive = package(role, meta[role.lower()], exe.read_bytes(), readme, extras)
            artifacts[archive.name] = archive.read_bytes()
            print(archive.name, sha(exe.read_bytes()))
    (OUT / "SHA256SUMS.txt").write_bytes(checksums(artifacts).replace(b"\r\n", b"\n"))


if __name__ == "__main__":
    main()
