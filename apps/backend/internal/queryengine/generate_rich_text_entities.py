"""Generate standard HTML character reference data; no network or third-party packages."""
import html
import html.entities
import json
from pathlib import Path

entities = {"&" + name: value for name, value in html.entities.html5.items() if name.endswith(";")}
for codepoint in range(160):
    decoded = html.unescape(f"&#{codepoint};")
    if decoded != chr(codepoint):
        entities[f"#{codepoint}"] = decoded
Path(__file__).with_name("rich_text_entities.json").write_text(
    json.dumps(entities, ensure_ascii=True, separators=(",", ":"), sort_keys=True) + "\n"
)
