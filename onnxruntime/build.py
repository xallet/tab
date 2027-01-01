#!/usr/bin/env python3
"""Build the provider using a pinned published library, outside the workspace."""
import argparse
import hashlib
from pathlib import Path
import subprocess
import tempfile
import urllib.request

PACKAGE = "Ext.ML.Windows.0.5.0.nupkg"
URL = "https://github.com/webong/ext/releases/download/ext-windows-v0.5.0/" + PACKAGE
SHA256 = ""  # Set when ext-windows-v0.5.0 is published.


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("runtime", choices=["win-x64", "linux-x64", "osx-arm64"])
    parser.add_argument("--output", required=True, type=Path)
    args = parser.parse_args()
    root = Path(__file__).resolve().parent
    platform = {"win": "Windows", "linux": "Linux", "osx": "MacOS"}[args.runtime.split("-")[0]]
    project = root / platform.lower() / f"Ext.ML.{platform}.Guest.csproj"
    with tempfile.TemporaryDirectory(prefix="ext-onnx-feed-") as temporary:
        feed = Path(temporary)
        data = urllib.request.urlopen(URL, timeout=120).read()
        if hashlib.sha256(data).hexdigest() != SHA256:
            raise SystemExit("published library checksum mismatch")
        (feed / PACKAGE).write_bytes(data)
        subprocess.run([
            "dotnet", "publish", str(project), "-c", "Release", "-r", args.runtime,
            "--self-contained", "true", "-p:PublishSingleFile=true",
            "-p:IncludeNativeLibrariesForSelfExtract=true",
            "--source", str(feed), "--source", "https://api.nuget.org/v3/index.json",
            "-o", str(args.output.resolve()),
        ], check=True)


if __name__ == "__main__":
    main()
