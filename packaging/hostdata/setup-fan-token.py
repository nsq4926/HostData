#!/usr/bin/env python3
"""Create HostData read/write API tokens in CoolerControl.

Logs in once with the CoolerControl admin password (CCAdmin), removes old
hostdata-* tokens, creates a read-only and a read/write token, and stores
them in a root-only JSON file for hostdata-web.
"""
import argparse
import base64
import getpass
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request
from http.cookiejar import CookieJar


def request(opener, method, url, body=None, auth=None):
    data = None
    headers = {"Accept": "application/json"}
    if body is not None:
        data = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    if auth:
        headers["Authorization"] = "Basic " + base64.b64encode(auth.encode()).decode()
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with opener.open(req, timeout=10) as resp:
            raw = resp.read()
            return resp.status, raw
    except urllib.error.HTTPError as e:
        raw = e.read()
        return e.code, raw


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--url", default="http://127.0.0.1:11987")
    ap.add_argument("--output", default="/etc/hostdata/coolercontrol.token")
    ap.add_argument("--password-env", default="HOSTDATA_CC_PASSWORD")
    args = ap.parse_args()
    base = args.url.rstrip("/")

    password = os.environ.get(args.password_env)
    if not password:
        password = getpass.getpass("CoolerControl 管理员密码 (CCAdmin): ")
    if not password:
        print("error: empty password", file=sys.stderr)
        return 1

    jar = CookieJar()
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))

    status, raw = request(opener, "POST", base + "/login", auth="CCAdmin:" + password)
    if status != 200:
        print(f"error: CoolerControl login failed (HTTP {status}): {raw.decode(errors='replace')}", file=sys.stderr)
        return 1

    # Remove previously created HostData tokens so re-running is idempotent.
    status, raw = request(opener, "GET", base + "/tokens")
    if status == 200:
        try:
            tokens = json.loads(raw).get("tokens", [])
        except Exception:
            tokens = []
        for tok in tokens:
            label = str(tok.get("label", ""))
            tid = tok.get("id")
            if tid and label.startswith("hostdata-"):
                request(opener, "DELETE", base + "/tokens/" + urllib.parse.quote(str(tid), safe=""))

    tokens = {}
    for key, label, write_access in (("read", "hostdata-read", False), ("write", "hostdata-write", True)):
        status, raw = request(opener, "POST", base + "/tokens", {"label": label, "write_access": write_access})
        if status != 200:
            print(f"error: create token {label} failed (HTTP {status}): {raw.decode(errors='replace')}", file=sys.stderr)
            return 1
        try:
            tokens[key] = json.loads(raw)["token"]
        except Exception as e:
            print(f"error: unexpected token response for {label}: {e}", file=sys.stderr)
            return 1

    out = os.path.abspath(args.output)
    os.makedirs(os.path.dirname(out), exist_ok=True)
    tmp = out + ".tmp"
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as f:
        json.dump(tokens, f, indent=2)
        f.write("\n")
    os.replace(tmp, out)
    os.chmod(out, 0o600)
    print(f"ok: wrote CoolerControl API tokens to {out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
