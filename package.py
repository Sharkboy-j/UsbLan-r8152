#!/usr/bin/env python3
import argparse
from concurrent.futures import ThreadPoolExecutor
from hashlib import sha256
from io import BytesIO
import os
from pathlib import Path
import re
import subprocess
import tarfile

os.chdir(Path(__file__).resolve().parent)
platforms = {
    "arm": "alpine alpine4k armada38x monaco".split(),
    "arm64": "armada37xx rtd1296 rtd1619b".split(),
    "amd64": ("apollolake avoton braswell broadwell broadwellnk broadwellnkv2 "
              "broadwellntbap bromolow denverton epyc7002 epyc7003 epyc7003ntb "
              "geminilake geminilakenk grantley icelaked kvmx64 purley r1000 "
              "r1000nk v1000 v1000nk").split(),
}
info = Path("package/INFO").read_text()
version = re.search(r'^version="([^"]+)"', info, re.M)[1]
output = Path("dist") / version


def archive(files, mode="w"):
    buffer = BytesIO()
    with tarfile.open(fileobj=buffer, mode=mode, format=tarfile.USTAR_FORMAT) as tar:
        for name, content in sorted(files.items()):
            entry = tarfile.TarInfo(name)
            entry.uname = entry.gname = "root"
            entry.size = len(content)
            executable = name in {"ui/api.cgi", "bin/updater"} or (name.startswith("scripts/") and "." not in name)
            entry.mode = 0o755 if executable else 0o644
            tar.addfile(entry, BytesIO(content))
    return buffer.getvalue()


def build(target):
    cpu, models = target
    subprocess.run(["./build.sh", cpu], check=True)
    binary = Path("bin", cpu, "api.cgi").read_bytes()
    unit = Path("service/usblan.service").read_bytes()
    updater = Path("bin", cpu, "updater").read_bytes()
    ui = {"ui/api.cgi": binary, "bin/updater": updater}
    for path in Path("ui").rglob("*"):
        if path.is_file() and (path.name == "config" or path.suffix in {".js", ".css", ".html", ".png"}):
            content = path.read_bytes()
            ui[str(path)] = content if path.suffix == ".png" else content.replace(b"@VERSION@", version.encode())
    files = {str(p.relative_to("package")): p.read_bytes() for p in Path("package").glob("*/*")
             if p.is_file() and not p.name.startswith(".")}
    files["scripts/updater.sha256"] = f"{sha256(updater).hexdigest()}  updater\n".encode()
    files["scripts/usblan.service"] = unit
    files["scripts/system.sha256"] = (f"{sha256(binary).hexdigest()}  usblan\n"
                                      f"{sha256(unit).hexdigest()}  usblan.service\n").encode()
    files["package.tgz"] = archive(ui, "w:xz")
    files["PACKAGE_ICON.PNG"] = ui["ui/images/lan_72.png"]
    files["PACKAGE_ICON_256.PNG"] = ui["ui/images/lan_256.png"]
    size = (sum(map(len, ui.values())) + 1023) // 1024
    for model in models:
        files["INFO"] = (info.replace("@ARCH@", model) + f'extractsize="{size}"\n').encode()
        (output / f"USBLan-{model}-{version}_7.4.spk").write_bytes(archive(files))
    print(cpu, len(models), "packages in", output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("models", nargs="*", metavar="PLATFORM")
    models = set(parser.parse_args().models)
    unknown = models.difference(*platforms.values())
    if unknown:
        parser.error("Unknown platforms: " + ", ".join(sorted(unknown)))
    output.mkdir(parents=True, exist_ok=True)
    targets = [(cpu, [m for m in names if not models or m in models]) for cpu, names in platforms.items()]
    with ThreadPoolExecutor(max_workers=3) as executor:
        list(executor.map(build, (target for target in targets if target[1])))
