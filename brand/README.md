# Automan icon set

A white phone, tilted, on an orange field, with a flat cartoon face on its dark screen: round white eyes with dark pupils glancing aside, pink blush and a small smile. The face stands for the agent working on the phone.

Redrawn for the rename to Automan on 2026-12-01.

## Source SVGs

| File | Use |
| --- | --- |
| `automan-icon-1024.svg` | Full-bleed master, opaque, no corner mask. Source for store art, iOS-style exports and Icon Composer layers. |
| `automan-macos-1024.svg` | macOS app icon: 824 px rounded square (continuous corners) on a 1024 canvas, transparent margin, soft shadow. |
| `automan-windows-256.svg` | Windows app icon, 256 canvas. |
| `automan-linux-128.svg` | Linux app icon (hicolor `scalable`), with a darker bottom edge for depth. |
| `automan-android-foreground.svg`, `automan-android-background.svg` | Android adaptive icon layers (108 dp canvas; the phone stays inside the 66 dp safe circle). The companion's `ic_launcher_*.xml` are hand-converted from them, without the shadow (vector drawables have no blur). |
| `automan-32.svg`, `automan-16.svg` | Redrawn on the pixel grid for favicons, tray icons and small Windows and Linux sizes. |
| `automan-menubar-template.svg` | macOS menu bar template image, 18 x 18 pt, black and alpha only (the system tints it). |
| `automan-preview.png` | Everything above at real sizes on light and dark backgrounds. |

## Exports (`export/`)

| File | Contents |
| --- | --- |
| `Automan.icns`, `Automan.iconset/` | macOS app icon, 16 to 1024 px (@1x and @2x), built with `iconutil`. |
| `automan.ico` | Windows icon: 16, 24, 32, 48, 64, 128, 256 px. The 16 and 32 px frames are the redrawn versions. |
| `favicon.ico`, `apple-touch-icon.png` | Web: 16 + 32 px favicon; 180 px opaque touch icon. |
| `linux/hicolor/` | `<size>/apps/automan.png` for 16 to 512 px, plus `scalable/apps/automan.svg`. Copy into `/usr/share/icons/hicolor` (or the app's own icon theme dir). |
| `menubar/automanTemplate.png`, `automanTemplate@2x.png`, `automanTemplate.svg` | macOS status item image. The `Template` suffix makes AppKit treat it as a template image. |

All PNGs were rendered from the SVGs with `rsvg-convert` on a transparent background.

## Palette

| Role | Value |
| --- | --- |
| Field (dominant) | `#FFA24D` to `#FF5A1F`, with a soft `#FFD2A6` lift in the middle |
| Body (neutral) | `#FFFFFF` to `#EFE4D3` (warm white) |
| Screen (ink) | `#2B3144` to `#151923` |
| Face | eyes and mouth `#FFFFFF`, pupils `#151923`, blush `#FF7F95` |
| Depth | shadow `#A83A00`; Linux bottom edge `#C2410C` |

## Construction notes

- One design in a 100-unit art space: the field fills it; the phone body is 44 × 70 with 13 corners, the screen 34 × 58 with 8.5 corners, both tilted 8 degrees about (50, 51); the face is drawn at 1.45 times about the screen's center.
- The face is flat: solid colors, no gradients or gloss. Only the body and the screen keep soft gradients, and the phone a soft shadow.
- The 32 and 16 px versions drop the tilt and the shadow so edges stay crisp; the 16 px eyes are plain white, without pupils.
- The menu bar template is the filled body with the eyes cut out around their pupils.
- No text, no trademark-like monogram, no platform logos.

