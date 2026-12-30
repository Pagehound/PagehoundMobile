"""Mirror the Android vector paths in iOS template assets. Pass --check in tests."""
import sys
import xml.etree.ElementTree as ET
from pathlib import Path

root = Path(__file__).resolve().parents[1]
android = root / "android/app/src/main/res/drawable"
assets = root / "ios/Pagehound/Assets.xcassets"
namespace = "{http://schemas.android.com/apk/res/android}"
for name in (
    "house", "books", "shelves", "pulse", "activity", "server_tools",
    "headphones", "read_book", "narration", "downloads",
    "volume", "author", "series", "genre",
    "account_settings", "appearance", "reconnect", "sign_out",
    "covers", "filters", "bookmark", "contents", "refresh", "editions", "privacy",
    "upload", "convert", "add_reader", "share", "lock", "withdraw", "trash",
    "clear_rating", "add", "edit", "artwork", "lookup", "link_editions", "unlink_editions",
    "finished", "unfinished", "reset_progress", "restore", "pause", "resume",
    "stop_analysis", "retry", "narration_menu",
):
    # iOS menus use the intrinsic SVG size. Keep the larger hero icon intact.
    source = "narration" if name == "narration_menu" else name
    vector = ET.parse(android / (source + ".xml")).getroot()
    width = vector.attrib[namespace + "viewportWidth"]
    height = vector.attrib[namespace + "viewportHeight"]
    path, = vector.findall("path")
    if (path.get(namespace + "strokeLineCap") != "round"
            or path.get(namespace + "strokeLineJoin") != "round"
            or path.get(namespace + "fillColor") is not None):
        sys.exit(f"{name} must have round caps and joins and no fill")
    data = path.attrib[namespace + "pathData"]
    stroke = path.attrib[namespace + "strokeWidth"]
    size = "24" if name == "narration_menu" else width
    svg = f"""<svg xmlns="http://www.w3.org/2000/svg" width="{size}" height="{size}" viewBox="0 0 {width} {height}">
  <path d="{data}" stroke="black" stroke-width="{stroke}" stroke-linecap="round" stroke-linejoin="round" fill="none"/>
</svg>
"""
    manifest = """{
  "images": [{"filename": "icon.svg", "idiom": "universal"}],
  "info": {"author": "xcode", "version": 1},
  "properties": {"preserves-vector-representation": true, "template-rendering-intent": "template"}
}
"""
    for filename, content in (("icon.svg", svg), ("Contents.json", manifest)):
        target = assets / (name + ".imageset") / filename
        if "--check" in sys.argv:
            if not target.is_file() or target.read_text() != content:
                sys.exit(f"Run scripts/icons.py to update {target}")
        else:
            target.parent.mkdir(exist_ok=True)
            target.write_text(content)
