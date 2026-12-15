"""Print tagline.svg paths: uv run --with uharfbuzz --with fonttools python tagline.py FONT LINE [LINE...]"""
import sys
import uharfbuzz as hb
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.boundsPen import BoundsPen
from io import BytesIO

SIZE, LEFT, BASE0, LEADING, TRACK = 44, 120, 362, 58, 0.004
AXES = dict(wght=500, opsz=30, SOFT=0, WONK=0)
font_path, lines = sys.argv[1], sys.argv[2:]
tt = TTFont(font_path)
buf = BytesIO(); instantiateVariableFont(TTFont(font_path), AXES).save(buf); data = buf.getvalue()
upem = tt["head"].unitsPerEm
hbfont = hb.Font(hb.Face(data))
gs = tt.getGlyphSet(location=AXES, normalized=False); order = tt.getGlyphOrder()
scale = SIZE / upem
fmt = lambda v: ("%.2f" % v).rstrip("0").rstrip(".")
bbox = [1e9, 1e9, -1e9, -1e9]
for i, line in enumerate(lines):
    b = hb.Buffer(); b.add_str(line); b.guess_segment_properties()
    hb.shape(hbfont, b, {})
    pen = SVGPathPen(gs, ntos=fmt)
    x = 0.0; y = BASE0 + i * LEADING
    for info, pos in zip(b.glyph_infos, b.glyph_positions):
        name = order[info.codepoint]
        ox = LEFT + (x + pos.x_offset) * scale
        t = (scale, 0, 0, -scale, ox, y - pos.y_offset * scale)
        gs[name].draw(TransformPen(pen, t))
        bp = BoundsPen(gs); gs[name].draw(TransformPen(bp, t))
        if bp.bounds:
            bbox = [min(bbox[0], bp.bounds[0]), min(bbox[1], bp.bounds[1]), max(bbox[2], bp.bounds[2]), max(bbox[3], bp.bounds[3])]
        x += pos.x_advance + TRACK * upem
    print(f'  <path fill="#A9B6CA" d="{pen.getCommands()}"/>')
    print(f"line {i}: right edge {LEFT + (x - TRACK*upem) * scale:.1f}", file=sys.stderr)
print("bbox", [round(v, 2) for v in bbox], file=sys.stderr)
