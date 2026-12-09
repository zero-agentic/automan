# Automan icon set

A white phone, tilted, on an orange field, with a flat cartoon face on its dark screen: round white eyes with dark pupils glancing aside, pink blush and a small smile. The face stands for the agent working on the phone.

Redrawn for the rename to Automan on 2026-12-01. The desktop client embeds some of these files through `assets.go`.

## Source SVGs (`svg/`)

| File | Use |
| --- | --- |
| `automan-icon-1024.svg` | Full-bleed master, opaque, no corner mask. Source for store art, iOS-style exports and Icon Composer layers. |
| `automan-macos-1024.svg` | macOS app icon: 824 px rounded square (continuous corners) on a 1024 canvas, transparent margin, soft shadow. |
| `automan-windows-256.svg` | Windows app icon, 256 canvas. |
| `automan-linux-128.svg` | Linux app icon (hicolor `scalable`), with a darker bottom edge for depth. |
| `automan-android-foreground.svg`, `automan-android-background.svg` | Android adaptive icon layers (108 dp canvas; the phone stays inside the 66 dp safe circle). The companion's `ic_launcher_*.xml` are hand-converted from them, without the shadow (vector drawables have no blur). |
| `automan-32.svg`, `automan-16.svg` | Redrawn on the pixel grid for favicons, tray icons and small sizes. The client's sidebar shows `automan-32.svg`. |
| `automan-menubar-template.svg` | macOS menu bar template image, 18 × 18 pt, black and alpha only (the system tints it). |

`brand/automan-preview.png` shows them all at real sizes on light and dark backgrounds.

## Exports

| File | Contents |
| --- | --- |
| `icon/Automan.icns` | macOS app icon, 16 to 1024 px (@1x and @2x), built with `iconutil`; `mygo build` uses it (`macos.icon`). |
| `icon/automan-macos-1024.png` | The macOS icon at 1024 px, the PNG `mygo build` turns into the Windows and Linux icons. |
| `icon/automan-ios-1024.png` | The iPhone helper's icon: `svg/automan-icon-1024.svg` at 1024 px, full bleed and opaque (iOS masks the corners). Automan embeds it on macOS (`assets.IOSIcon`) and compiles it with `actool` into the WebDriverAgent helper it builds, which then shows as Automan Helper with this icon. |
| `icon/automan.ico` | Windows icon: 16, 24, 32, 48, 64, 128, 256 px. The 16 and 32 px frames are the redrawn versions. |
| `icon/hicolor/` | `<size>/apps/automan.png` for 16 to 512 px, plus `scalable/apps/automan.svg`, for Linux icon themes. The 32 px one is the tray icon on Windows and Linux. |
| `tray/automanTemplate.png`, `automanTemplate@2x.png`, `automanTemplate.svg` | macOS status item image. The `Template` suffix makes AppKit treat it as a template image. |
| `brand/export/Automan.icns`, `Automan.iconset/` | macOS app icon, as `icon/Automan.icns`, with the iconset `iconutil` built it from (16 to 1024 px, @1x and @2x). |
| `brand/export/automan.ico` | Windows icon, as `icon/automan.ico`. |
| `brand/export/favicon.ico`, `apple-touch-icon.png` | Web: 16 + 32 px favicon; 180 px opaque touch icon. |
| `brand/export/linux/hicolor/` | Linux icon theme sizes, as `icon/hicolor/`. Copy into `/usr/share/icons/hicolor` (or the app's own icon theme dir). |
| `brand/export/menubar/` | The macOS status item images, as `tray/`. |

All PNGs were rendered from the SVGs with `rsvg-convert` on a transparent background, except `icon/automan-ios-1024.png`, which has no transparency: iOS fills an icon's transparent pixels with black.

## Palette

| Role | Value |
| --- | --- |
| Field (dominant) | `#FFA24D` to `#FF5A1F`, with a soft `#FFD2A6` lift in the middle |
| Body (neutral) | `#FFFFFF` to `#EFE4D3` (warm white) |
| Screen (ink) | `#2B3144` to `#151923` |
| Face | eyes and mouth `#FFFFFF`, pupils `#151923`, blush `#FF7F95` |
| Depth | shadow `#A83A00`; Linux bottom edge `#C2410C` |

The orange stays inside the logo. The client's own colors (the watermelon selection mark and focus ring, the amber of "Needs you", the red of "Stop") are in `docs/notes/client.md`.

## Construction notes

- One design in a 100-unit art space: the field fills it; the phone body is 44 × 70 with 13 corners, the screen 34 × 58 with 8.5 corners, both tilted 8 degrees about (50, 51); the face is drawn at 1.45 times about the screen's center.
- The face is flat: solid colors, no gradients or gloss. Only the body and the screen keep soft gradients, and the phone a soft shadow.
- The 32 and 16 px versions drop the tilt and the shadow so edges stay crisp; the 16 px eyes are plain white, without pupils.
- The menu bar template is the filled body with the eyes cut out around their pupils.
- No text, no trademark-like monogram, no platform logos.

## README images (`readme/`)

Each picture with words has a Chinese copy, `-zh` before the extension. All of them show demo data on fake phones, never a real device.

| File | Contents |
| --- | --- |
| `readme/demo.gif` | Automan's window (760 wide, about 22 s) during a scripted run on a fake phone: the agent reorders lunch and the Place order tap waits until Allow is clicked. |
| `readme/card-*.jpg` | Cards (1270 × 760): a peach gradient, a bold title, a subtitle and a framed crop of Automan's window. approval, modes, second-screen, take-over, recording and ask-automan. |
| `readme/add-android.png`, `checkup.png`, `agents.png` | Automan's own screens at 2×: Add phone › Android, a phone's Checkup, Settings › Agents. |
| `readme/social-preview.png` | The repository's social preview (1280 × 640). GitHub reads it only from Settings › General › Social preview, so upload it there. |

They were drawn by MyGo's test renderer at scale 2 from the fake scenarios in `apps/desktop/ui/fakeapi`, with the phone screens drawn in HTML, and the cards composed in HTML and rendered with headless Chrome (scripts kept outside the repository).
