"""Makes the font files from the package @fontsource-variable/tiktok-sans.

They keep only the weights, widths and sizes in use. Needs `pip install fonttools brotli`; run it after `npm ci` in web/.
"""

import io
from pathlib import Path

from fontTools import subset
from fontTools.otlLib.optimize.gpos import compact
from fontTools.ttLib import TTFont
from fontTools.varLib import instancer

here = Path(__file__).parent
source = here.parent.parent / "web/node_modules/@fontsource-variable/tiktok-sans"
axes = {"wght": (400, 650), "wdth": (92, 100), "opsz": (13, 24), "slnt": 0}
features = ["kern", "mark", "mkmk", "ccmp", "locl", "calt", "tnum", "rvrn"]

for file in sorted(source.glob("files/*-standard-normal.woff2")):
    font = TTFont(file, recalcTimestamp=False)
    instancer.instantiateVariableFont(font, {a.axisTag: axes[a.axisTag] for a in font["fvar"].axes}, inplace=True)
    # The subsetter needs the font as it is after saving.
    saved = io.BytesIO()
    font.save(saved)
    font = TTFont(saved, recalcTimestamp=False)
    options = subset.Options(layout_features=features, hinting=False, name_IDs=["*"], notdef_outline=True)
    subsetter = subset.Subsetter(options)
    subsetter.populate(unicodes=font.getBestCmap().keys())
    subsetter.subset(font)
    compact(font, 5)
    font.flavor = "woff2"
    target = here / file.name.replace("-standard-normal", "")
    font.save(target)
    print(f"{target.name:32} {file.stat().st_size / 1024:6.1f} KB, now {target.stat().st_size / 1024:6.1f} KB")

(here / "LICENSE").write_bytes((source / "LICENSE").read_bytes())
