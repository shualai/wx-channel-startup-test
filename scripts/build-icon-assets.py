"""Export the generated icon into application formats, without redrawing it.

The raster source is generated with the user's create-image workflow. This
script only resizes and converts formats for Windows and browser icon slots.
"""
from pathlib import Path

from PIL import Image


ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "desktop" / "assets" / "app-icon-source.png"
WINDOWS_ICON = ROOT / "desktop" / "assets" / "app-icon.ico"
WEB = ROOT / "frontend" / "public"


def main():
    with Image.open(SOURCE) as source:
        if source.width != source.height:
            raise ValueError("Application icon source must be square")
        icon = source.convert("RGBA")

    assets = WEB / "assets"
    assets.mkdir(parents=True, exist_ok=True)
    for name, size in (("app-icon.png", 512), ("app-icon-192.png", 192), ("favicon-32.png", 32)):
        icon.resize((size, size), Image.Resampling.LANCZOS).save(assets / name, optimize=True)

    sizes = [(size, size) for size in (16, 24, 32, 48, 64, 128, 256)]
    icon.save(WINDOWS_ICON, format="ICO", sizes=sizes)
    (WEB / "favicon.ico").write_bytes(WINDOWS_ICON.read_bytes())
    icon.resize((512, 512), Image.Resampling.LANCZOS).save(ROOT / "winres" / "icon.png", optimize=True)
    print(f"Source: {SOURCE}")
    print(f"Windows icon: {WINDOWS_ICON}")
    print(f"Browser icons: {assets}")


if __name__ == "__main__":
    main()
