#!/usr/bin/env python3
"""Generate a self-contained offline copy of the real API explorer."""
import argparse
import json
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[1]
UI = ROOT / "api/internal/apidocs"
OUT = ROOT / "docx/portal-ui/apidox.html"


def render():
    raw = (ROOT / "api/openapi.yaml").read_text()
    payload = json.dumps(
        {"spec": yaml.safe_load(raw), "yaml": raw,
         "catalog": json.loads((ROOT / "api/internal/permissions/catalog/catalog.json").read_text())},
        ensure_ascii=False, separators=(",", ":"),
    ).replace("<", "\\u003c")
    html = (UI / "index.html").read_text()
    js = (UI / "explorer.js").read_text()
    js = js.replace("const origin = window.location.origin;",
                    'const origin = "https://kube-aiops.example.com";')
    start = js.index("const fetchDocument = async path => {")
    end = js.index("\n};", start) + len("\n};")
    js = js[:start] + '''const offline = JSON.parse(byId("offline-data").textContent);
const fetchDocument = async path => path.endsWith("catalog.json") ? offline.catalog : offline.spec;
for (const a of document.querySelectorAll(".downloads a")) {
  const isYaml = a.download.endsWith(".yaml");
  a.href = URL.createObjectURL(new Blob([isYaml ? offline.yaml : JSON.stringify(offline.spec, null, 2)], {
    type: isYaml ? "application/yaml" : "application/json"
  }));
}''' + js[end:]
    js = js.replace(" · 与当前 API 镜像同步", " · 离线构建快照")
    html = html.replace('<link rel="stylesheet" href="/apidox/explorer.css">',
                        "<style>\n" + (UI / "explorer.css").read_text() + "\n</style>")
    html = html.replace('<script defer src="/apidox/explorer.js"></script>', "")
    html = html.replace('<a class="secondary" href="/">返回平台</a>',
                        '<span class="muted">离线演示 · 不调用业务接口</span>')
    html = html.replace("<span>当前服务</span>", "<span>示例服务</span>")
    return html.replace("</body>", '<script type="application/json" id="offline-data">' +
                        payload + "</script>\n<script>\n" + js + "\n</script>\n</body>")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    result = render()
    if args.check:
        if not OUT.is_file() or OUT.read_text() != result:
            raise SystemExit("API explorer prototype is stale; run scripts/generate-apidox-prototype.py")
        print("API explorer prototype: PASS")
    else:
        OUT.write_text(result)
