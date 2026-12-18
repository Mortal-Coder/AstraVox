"""Build the standalone Windows x64 voice demo without touching release metadata."""
import hashlib
import os
from pathlib import Path
import subprocess
import tempfile
import zipfile

here = Path(__file__).resolve().parent
repo = here.parents[1]
dest = repo / "dist" / "p2p-voice" / "AstraVox-P2P-Voice-Demo-Win64.zip"
dest.parent.mkdir(parents=True, exist_ok=True)
with tempfile.TemporaryDirectory() as tmp:
    exe = Path(tmp) / "AstraVox-P2P-Voice.exe"
    subprocess.run(
        ["go", "build", "-mod=readonly", "-buildvcs=false", "-trimpath",
         "-ldflags=-s -w -H=windowsgui", "-o", exe, "."],
        cwd=here, env=dict(os.environ, GOOS="windows", GOARCH="amd64", CGO_ENABLED="0"),
        check=True,
    )
    items = {
        exe.name: exe.read_bytes(),
        "使用说明.txt": (here / "README.md").read_text(encoding="utf-8").replace("\n", "\r\n").encode("utf-8-sig"),
        "LICENSE": (repo / "LICENSE").read_bytes(),
        "THIRD-PARTY.txt": (repo / "THIRD-PARTY.txt").read_bytes(),
    }
    items["SHA256SUMS.txt"] = "".join(
        f"{hashlib.sha256(data).hexdigest()}  {name}\n" for name, data in items.items()
    ).encode("utf-8")
    with zipfile.ZipFile(dest, "w") as archive:
        for name, data in items.items():
            archive.writestr(zipfile.ZipInfo(name), data, compress_type=zipfile.ZIP_DEFLATED)
print(dest)
print("SHA256", hashlib.sha256(dest.read_bytes()).hexdigest())
