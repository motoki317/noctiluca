# Logo and colors

The mark is a round cell with a blue dot seated in a lower-left groove, evoking *Noctiluca scintillans* (sea sparkle) and a thought bubble. The dot is the only saturated color.

Three circles with centers on one 45° line define the mark. Taking the cell radius as 6 units:

- The dot has radius 2 units, centered 7 units from the cell center.
- The groove cuts a circle of radius 3 units around the dot center out of the cell, leaving a 1-unit gap.

A light shape on a dark background looks larger than the same shape dark on light. Dark-background variants (`logo-dark.svg`, `lockup-dark.svg`, and `avatar.svg` on Night) compensate by shrinking the cell and dot radii by 0.05 units and lowering the wordmark weight.

The wordmark and tagline use [Fraunces](https://github.com/undercasetype/Fraunces) converted to outlines, so no file needs the font and no script regenerates them. The wordmark uses weight 600 (580 in `lockup-dark.svg`), optical size 72, and hand-adjusted letter spacing.

| Name | Color | Use |
|---|---|---|
| Ink | `#0E1A2B` | Cell and wordmark on light backgrounds |
| Pale | `#E9EEF6` | Cell and wordmark on dark backgrounds |
| Blue | `#1677E5` | Dot on light backgrounds |
| Bright blue | `#4DA8FF` | Dot on dark backgrounds |
| Night | `#0B1524` | Background of the avatar |
| Mist | `#A9B6CA` | Tagline on the social images |

## Files

Logo and lockup SVGs have transparent backgrounds.

- `assets/logo.svg`, `assets/logo-dark.svg`: the mark.
- `assets/lockup.svg`, `assets/lockup-dark.svg`: mark with wordmark.
- `assets/avatar.svg`, `assets/avatar.png` (512×512): mark on Night for chat accounts. The mark stays intact under circular crops.
- `assets/social-2x1.png` (1280×640): GitHub social preview and the docs site's link preview (`og:image`). After changing it, re-upload it under Settings → General → Social preview (GitHub does not read it from the repository).
- `assets/social-16x9.png` (1280×720): README header image.

## Social images

Each social image renders the mark as a raised relief on dark paper in Blender Cycles, with the lockup and tagline beside it. Rebuild both with:

```sh
assets/social/build.sh
```

Requires `nix` and `uv`. After `nix` downloads Blender on the first run, a build takes about 20 seconds on a 24-thread CPU. Two builds on the same machine wrote the same bytes. Builds on different machines have not been compared.

For each size, the script runs:

1. `assets/social/scene.py`: renders the relief using the outline and dot color from `assets/logo-dark.svg`.
2. `assets/social/compose.py`: overlays `assets/lockup-dark.svg` and `assets/social/tagline.svg` and adds film grain.

`assets/social/layout.py` defines positions and sizes for the relief, lockup, and tagline.

`assets/social/tagline.svg` stores the tagline as outlines. To change it:

1. Download `Fraunces[SOFT,WONK,opsz,wght].ttf` from [google/fonts](https://github.com/google/fonts/tree/main/ofl/fraunces).
2. Run `uv run --with uharfbuzz --with fonttools python assets/social/tagline.py <font> <line>...` with one argument per line. It sets the text in Fraunces at 44 px, weight 500, optical size 30, SOFT 0, WONK 0, 0.004 em letter spacing, and 58 px between baselines, with the first baseline at y = 362 in 1280×640 coordinates. It prints one `<path>` per line, and the right edge of each line and the bounding box on stderr.
3. Replace the paths in `tagline.svg`. Set `viewBox` starting at `TAGLINE_VIEWPORT_LEFT_PX` and `TAGLINE_VIEWPORT_TOP_PX` from `layout.py` to enclose the paths, and set `width` and `height` equal to the `viewBox` size.
