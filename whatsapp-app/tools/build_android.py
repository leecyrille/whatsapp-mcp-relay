"""Builds, signs and publishes the Dashboards phone app to the relay's downloads folder, where phones
download it (/download) and the installed app finds updates (/api/update/android).

    python tools/build_android.py            # build version.txt's version and publish it
    python tools/build_android.py --bump     # add one to the patch number first

Needs Node (for the dashboard screens), a JDK 17 and the Android SDK; their folders come from JAVA_HOME and
ANDROID_HOME, or toolchain\\jdk17 and toolchain\\android-sdk next to this folder. The signing key is made on
first use in secrets\\ next to this folder and never leaves this PC: keep it, because Android only installs an
update signed with the same key. The relay's address is built in from site.json, so the APK stays private.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import secrets
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
APP = ROOT / "app"
ANDROID = ROOT / "android"
MCP = ROOT.parent
SECRETS = MCP / "secrets"
KEYSTORE = SECRETS / "android-dashboards.jks"
SIGNING = SECRETS / "android-dashboards.properties"
RELAY_JSON = ROOT / "relay" / "bin" / "relay.json"
SITE = MCP / "site.json"


def tool_env() -> dict:
    env = dict(os.environ)
    env.setdefault("JAVA_HOME", str(MCP / "toolchain" / "jdk17"))
    env.setdefault("ANDROID_HOME", str(MCP / "toolchain" / "android-sdk"))
    env["PATH"] = str(Path(env["JAVA_HOME"]) / "bin") + os.pathsep + env["PATH"]
    return env


def ensure_key(env: dict) -> None:
    if SIGNING.is_file() and KEYSTORE.is_file():
        return
    SECRETS.mkdir(exist_ok=True)
    password = secrets.token_urlsafe(24)
    keytool = Path(env["JAVA_HOME"]) / "bin" / ("keytool.exe" if os.name == "nt" else "keytool")
    subprocess.run([str(keytool), "-genkeypair", "-keystore", str(KEYSTORE), "-alias", "dashboards",
                    "-keyalg", "RSA", "-keysize", "4096", "-validity", "36500",
                    "-storepass", password, "-keypass", password, "-dname", "CN=WA Relay Dashboards"],
                   check=True, env=env, stdout=subprocess.DEVNULL)
    SIGNING.write_text("\n".join([
        f"storeFile={KEYSTORE.as_posix()}", f"storePassword={password}", "keyAlias=dashboards", f"keyPassword={password}", "",
    ]), encoding="utf-8")
    print("signing key: made", KEYSTORE)


def relay_url() -> str:
    site = json.loads(SITE.read_text(encoding="utf-8"))
    return f"https://{site['hosts']['app']}.{site['domain']}"


def version_code(v: str) -> int:
    a, b, c = (int(x) for x in v.split("."))
    return a * 1_000_000 + b * 1_000 + c


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--bump", action="store_true")
    args = p.parse_args()
    vfile = ANDROID / "version.txt"
    version = vfile.read_text(encoding="utf-8").strip()
    if args.bump:
        a, b, c = version.split(".")
        version = f"{a}.{b}.{int(c) + 1}"
        vfile.write_text(version + "\n", encoding="utf-8")
    env = tool_env()
    ensure_key(env)
    npm = "npm.cmd" if os.name == "nt" else "npm"
    subprocess.run([npm, "run", "build:dash"], cwd=APP, check=True, env=env)
    gradlew = ANDROID / ("gradlew.bat" if os.name == "nt" else "gradlew")
    subprocess.run([str(gradlew), "--no-daemon", "assembleRelease", f"-PsigningProps={SIGNING}", f"-PrelayUrl={relay_url()}"],
                   cwd=ANDROID, check=True, env=env)
    built = ANDROID / "app" / "build" / "outputs" / "apk" / "release" / "app-release.apk"
    if not built.is_file():
        raise SystemExit("No signed APK was built. Is the signing key there?")
    downloads = Path(json.loads(RELAY_JSON.read_text(encoding="utf-8"))["downloads_dir"])
    name = f"WA-Relay-Dashboards_{version}.apk"
    target = downloads / name
    shutil.copyfile(built, target)
    digest = hashlib.sha256(target.read_bytes()).hexdigest()
    info = {"version": version, "version_code": version_code(version), "file": name, "sha256": digest}
    (downloads / "android.json").write_text(json.dumps(info, indent=2) + "\n", encoding="utf-8")
    print(f"Published {name}, {target.stat().st_size} bytes, SHA-256 {digest}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
