#!/usr/bin/env python3
"""Generate a SPDX 2.3 SBOM for the Windows amd64 delivery."""

from __future__ import annotations

import hashlib
import json
import os
import sys
from datetime import datetime, timezone


def sha256(path: str) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as fh:
        for chunk in iter(lambda: fh.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def pkg(spdx_id: str, name: str, version: str, license_id: str, download: str, comment: str = "") -> dict:
    item = {
        "SPDXID": spdx_id,
        "name": name,
        "versionInfo": version,
        "downloadLocation": download,
        "filesAnalyzed": False,
        "licenseConcluded": license_id,
        "licenseDeclared": license_id,
        "copyrightText": "NOASSERTION",
    }
    if comment:
        item["comment"] = comment
    return item


def main() -> int:
    if len(sys.argv) != 5:
        print("usage: generate-sbom.py OUT_JSON VERSION COMMIT PACKAGE_DIR", file=sys.stderr)
        return 2
    out_json, version, commit, package_dir = sys.argv[1:]
    files = []
    for root, _, names in os.walk(package_dir):
        for name in sorted(names):
            path = os.path.join(root, name)
            rel = os.path.relpath(path, package_dir).replace(os.sep, "/")
            files.append(
                {
                    "SPDXID": "SPDXRef-File-" + rel.replace("/", "-").replace(".", "-"),
                    "fileName": "./" + rel,
                    "checksums": [{"algorithm": "SHA256", "checksumValue": sha256(path)}],
                }
            )
    packages = [
        pkg(
            "SPDXRef-Package-gateway",
            "vff-smart-tv-gateway",
            version,
            "Apache-2.0",
            "https://github.com/vpnforfriends/vff-smart-tv-gateway",
            "Built from commit " + commit,
        ),
        pkg("SPDXRef-Package-xray", "Xray-core", "v26.12.22", "MPL-2.0", "https://github.com/XTLS/Xray-core"),
        pkg("SPDXRef-Package-miekg-dns", "github.com/miekg/dns", "v1.1.62", "BSD-3-Clause", "https://github.com/miekg/dns"),
        pkg("SPDXRef-Package-x-sys", "golang.org/x/sys", "v0.48.0", "BSD-3-Clause", "https://pkg.go.dev/golang.org/x/sys"),
        pkg("SPDXRef-Package-go", "Go standard library", "1.27.5", "BSD-3-Clause", "https://go.dev"),
        pkg("SPDXRef-Package-wails", "github.com/wailsapp/wails/v3", "v3.1.0", "MIT", "https://github.com/wailsapp/wails"),
        pkg("SPDXRef-Package-go-ole", "github.com/go-ole/go-ole", "v1.3.0", "MIT", "https://github.com/go-ole/go-ole"),
        pkg(
            "SPDXRef-Package-mozilla-ca",
            "Mozilla CA certificate bundle",
            "curl.se-caextract",
            "MPL-2.0",
            "https://curl.se/docs/caextract.html",
        ),
    ]
    relationships = [
        {"spdxElementId": "SPDXRef-DOCUMENT", "relationshipType": "DESCRIBES", "relatedSpdxElement": "SPDXRef-Package-gateway"}
    ]
    for dep in packages[1:]:
        relationships.append(
            {
                "spdxElementId": "SPDXRef-Package-gateway",
                "relationshipType": "DEPENDS_ON",
                "relatedSpdxElement": dep["SPDXID"],
            }
        )
    doc = {
        "spdxVersion": "SPDX-2.3",
        "dataLicense": "CC0-1.0",
        "SPDXID": "SPDXRef-DOCUMENT",
        "name": "vff-smart-tv-gateway-" + version + "-windows-amd64",
        "documentNamespace": "https://github.com/vpnforfriends/vff-smart-tv-gateway/sbom/" + version + "/" + commit,
        "creationInfo": {
            "created": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
            "creators": ["Tool: vff-smart-tv-gateway/scripts/generate-sbom.py", "Organization: VFF Smart TV Gateway"],
        },
        "packages": packages,
        "files": files,
        "relationships": relationships,
    }
    with open(out_json, "w", encoding="utf-8") as fh:
        json.dump(doc, fh, indent=2)
        fh.write("\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
