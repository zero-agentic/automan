package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
)

// palette holds the prototype's colors (its CSS variables), with the
// changes docs/notes/client.md explains: amber and red moved away from the
// brand's watermelon, which is added for the focus ring. Each is a pair,
// light and dark, which shows as the window's theme is: styles take them
// as they are and follow the theme without a binding.
type palette struct {
	bg, bg2, bg3, sel, panel s.Color
	line, line2              s.Color
	ink, ink2, ink3          s.Color
	hint                     s.Color // a field's placeholder

	accent, accentInk, accentBtn, accentTint, accentLine s.Color

	amber, amberDot, amberTint, amberLine, amberEdge s.Color
	red, redBtn, redTint, redLine                    s.Color
	green                                            s.Color

	ovl   s.Color // the agent's overlay on the mirror
	phone s.Color // the phone's bezel

	brand    s.Color // watermelon: the focus ring
	shadowLo s.Color // the two layers of the prototype's --shadow
	shadowHi s.Color
	// lift is the faint shadow under a push button and a card, which the
	// dark theme leaves out.
	lift, liftLo s.Color
	white        s.Color

	// The surfaces of the layout: the sidebar and the panel on the right
	// are the wings around the page, the cards sit on them, the groups of
	// rows sit on a page, and the rim is the phone's metal edge.
	wing, card, group, rim s.Color

	// segTrack is a segmented control's track and segOn its chosen segment.
	segTrack, segOn s.Color
}

// ld is a color of the palette: light, then dark.
func ld(light, dark string) s.Color { return s.LightDark(s.Hex(light), s.Hex(dark)) }

var pal = palette{
	bg: ld("#ffffff", "#1c1c1f"), bg2: ld("#f7f7f8", "#212125"), bg3: ld("#efeff2", "#2b2b30"), sel: ld("#e7e7ed", "#323238"), panel: ld("#ffffff", "#202024"),
	line: ld("#ebebef", "#2e2e34"), line2: ld("#d9d9e0", "#404047"),
	ink: ld("#1d1d22", "#ededf2"), ink2: ld("#5b5b64", "#b3b3bc"), ink3: ld("#6c6c75", "#a3a3ad"), hint: ld("#a6a6ae", "#6e6e77"),
	accent: ld("#5450d6", "#9895ff"), accentInk: ld("#4542c4", "#b0aeff"), accentBtn: ld("#5450d6", "#5b57e0"), accentTint: ld("#f1f0fd", "#262549"), accentLine: ld("#dad7fa", "#3d3b78"),
	amber: ld("#975800", "#f7a74e"), amberDot: ld("#df8601", "#f7a74e"), amberTint: ld("#fff7ed", "#322a23"), amberLine: ld("#f4dcbc", "#5a4530"), amberEdge: ld("#e79733", "#b6762a"),
	red: ld("#c32c18", "#f87a60"), redBtn: ld("#d2341f", "#d9442e"), redTint: ld("#fef0ed", "#3a1e19"), redLine: ld("#f0c6bd", "#723b31"),
	green: ld("#2f9e5a", "#4cc38a"), ovl: ld("#5048e5", "#7a73ff"), phone: ld("#131317", "#050506"),
	brand:    ld("#ee4d6c", "#ff8a9b"),
	shadowLo: s.LightDark(s.RGBA(18, 18, 28, 0.05), s.RGBA(0, 0, 0, 0.4)),
	shadowHi: s.LightDark(s.RGBA(18, 18, 28, 0.10), s.RGBA(0, 0, 0, 0.45)),
	lift:     s.LightDark(s.RGBA(18, 18, 28, 0.04), s.Transparent),
	liftLo:   s.LightDark(s.RGBA(18, 18, 28, 0.03), s.Transparent),
	white:    s.Hex("#ffffff"),
	wing:     ld("#f5f5f7", "#212125"), card: ld("#ffffff", "#29292e"), group: ld("#f7f7f9", "#232327"), rim: ld("#3a3a41", "#3c3c44"),
	segTrack: ld("#ebebef", "#18181b"), segOn: ld("#ffffff", "#3a3a41"),
}

// The themes of MyGo's own controls, made from the palette: the window
// follows the system's appearance (or the one Options forces) with them.
var lightTheme, darkTheme = theme(false), theme(true)

func theme(dark bool) *mg.Theme {
	side := func(c s.Color) s.Color {
		l, d, ok := c.Pair()
		switch {
		case !ok:
			return c
		case dark:
			return d
		}
		return l
	}
	t := *mg.LightTheme()
	if dark {
		t = *mg.DarkTheme()
	}
	t.Background, t.Surface = side(pal.bg), side(pal.panel)
	t.SurfaceHover, t.SurfacePressed = side(pal.bg3), side(pal.sel)
	t.Border, t.Text, t.TextMuted = side(pal.line2), side(pal.ink), side(pal.ink2)
	btn := side(pal.accentBtn)
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = btn, btn, btn, pal.white
	// MyGo's own controls keep the accent in a window that is not active,
	// as the client's buttons, drawn in the palette's colors, do.
	t.InactiveAccent = btn
	t.Danger, t.Warning, t.Success = side(pal.red), side(pal.amberDot), side(pal.green)
	t.Focus = side(pal.brand)
	t.FocusRingWidth = focusRing
	t.Selection = side(pal.accent).Alpha(0.28)
	t.FontSize = fsBody
	t.Radius = rControl
	return &t
}

// useTheme gives the window of the view running the palette's themes.
func useTheme() { mg.Current().SetThemes(lightTheme, darkTheme) }

// The type ramp. Every size the client draws text at is one of these,
// but for the few drawn things that are pictures more than text (a PIN's
// digits, a pairing code).
const (
	fsMicro    = 11 // meta under a name in a dense menu
	fsCaption  = 12 // eyebrows, counts, meta under a name, shortcuts
	fsSmall    = 13 // descriptions and secondary lines
	fsBody     = 14 // body text, rows and buttons
	fsHeadline = 15 // the titles of cards and groups
	fsTitle3   = 17 // the title of a page's header
	fsTitle2   = 20 // the title of a page's content and of dialogs
	fsTitle1   = 26 // the welcome and empty pages
)

// The weights: text, labels and controls, titles, and the largest titles.
const (
	fwRegular  = s.Regular
	fwMedium   = s.Medium
	fwSemibold = s.Semibold
	fwBold     = s.Bold
)

// The spacing scale, on a grid of 4 points.
const (
	sp1 = 4
	sp2 = 8
	sp3 = 12
	sp4 = 16
	sp5 = 20
	sp6 = 24
	sp8 = 32
)

// The radii, by the size of the thing rounded.
const (
	rSmall   = 6  // small buttons, chips, thumbnails
	rControl = 8  // buttons, rows, menu items
	rCard    = 12 // cards, tiles, popovers, the phone's keys
	rSheet   = 16 // dialogs
)

// focusRing is the width of the focus ring.
const focusRing = 2

// headerHeight is the height of the sidebar's brand row and of a page's
// header beside it, which line up.
const headerHeight = 52

// rowInset is the padding at the start of a row that can be selected, which
// section labels above rows share.
const rowInset = 12

// The text styles the screens share.
var (
	// eyebrow is a section's label over its rows.
	eyebrow = s.Of(s.FontSize(fsCaption), s.FontWeight(fwSemibold), s.TextColor(pal.ink3))
	// secondary is a line under a name or a title.
	secondary = s.Of(s.FontSize(fsSmall), s.TextColor(pal.ink2))
	// caption is meta beside or under a name: a count, a time.
	caption = s.Of(s.FontSize(fsCaption), s.TextColor(pal.ink2))
	// headline is a card's or a group's title.
	headline = s.Of(s.FontSize(fsHeadline), s.FontWeight(fwSemibold))
	// titleText is a page's title in its header.
	titleText = s.Of(s.FontSize(fsTitle3), s.FontWeight(fwSemibold))
)

// --- small building blocks, after the prototype's CSS classes ---

type btnKind int

const (
	btnDefault btnKind = iota
	btnPrimary
	btnRed
	btnQuiet // no fill and no border until hovered
)

type btnOpt struct {
	kind  btnKind
	small bool
	icon  *mg.SVG
	label string // accessible name for an icon-only button
	dark  bool   // the dark, translucent buttons over a tile
	// maxW is the most the button is wide, where it has less room than
	// its label takes: the label then keeps its start and its end, around
	// an ellipsis, and shows whole in a tooltip.
	maxW float32
	// shrink keeps a button of words no wider than the row or column it is
	// in, its label cut as with maxW where that has less room.
	shrink bool
}

// A button's sizes: its height and the padding beside its label, for a
// regular and a small one, and its border.
const (
	buttonHeight      = 34
	buttonPadX        = 14
	smallButtonHeight = 28
	smallButtonPadX   = 10
	buttonBorder      = 1
)

// The fills of buttons that the palette has no name for: the primary
// lighter under the pointer and darker pressed, the red one pressed, and
// the solid red one's.
var (
	primaryHover   = pal.accentBtn.Mix(s.RGB(255, 255, 255), 0.08)
	primaryPressed = pal.accentBtn.Mix(s.RGB(0, 0, 0), 0.12)
	redPressed     = pal.redTint.Mix(pal.redLine, 0.5)
	redBtnHover    = pal.redBtn.Mix(s.RGB(255, 255, 255), 0.08)
	redBtnPressed  = pal.redBtn.Mix(s.RGB(0, 0, 0), 0.12)
	overTile       = s.RGBA(20, 20, 24, 0.9)
)

// buttonStyles are the looks of button, by kind, size (1 small) and
// whether it is over a tile (1 dark).
var buttonStyles = func() (st [4][2][2]s.Attr) {
	for k := range st {
		for small := range st[k] {
			for dark := range st[k][small] {
				st[k][small][dark] = buttonStyle(btnKind(k), small == 1, dark == 1)
			}
		}
	}
	return st
}()

func buttonStyle(kind btnKind, small, dark bool) s.Attr {
	h, px, fs, r := float32(buttonHeight), float32(buttonPadX), float32(fsBody), float32(8)
	if small {
		h, px, fs, r = smallButtonHeight, smallButtonPadX, fsSmall, 7
	}
	size := s.Of(s.Height(h), s.Padding(0, px), s.Radius(r), s.Gap(7), s.Justify(s.Center), s.Align(s.Center),
		s.BorderWidth(buttonBorder), s.FontSize(fs), s.FontWeight(fwMedium), fade)
	if dark {
		fg := pal.white
		if kind == btnRed {
			fg = s.Hex("#ffb4a8")
		}
		return s.Of(size, s.Background(overTile), s.BorderColor(s.Transparent), s.TextColor(fg))
	}
	// A push button stands a hair off the page, as the system's do.
	push := s.Shadow(s.BoxShadow{Y: 1, Blur: 1, Color: pal.lift})
	switch kind {
	case btnPrimary:
		return s.Of(size, push, s.Background(pal.accentBtn), s.BorderColor(pal.accentBtn), s.TextColor(pal.white),
			s.Hover(s.Background(primaryHover), s.BorderColor(primaryHover)),
			s.Pressed(s.Background(primaryPressed), s.BorderColor(primaryPressed)))
	case btnQuiet:
		return s.Of(size, s.Background(s.Transparent), s.BorderColor(s.Transparent), s.TextColor(pal.ink2),
			s.Hover(s.Background(pal.bg3)), s.Pressed(s.Background(pal.sel)))
	case btnRed:
		return s.Of(size, push, s.Background(pal.panel), s.BorderColor(pal.redLine), s.TextColor(pal.red),
			s.Hover(s.Background(pal.redTint)), s.Pressed(s.Background(redPressed)))
	}
	return s.Of(size, push, s.Background(pal.panel), s.BorderColor(pal.line2), s.TextColor(pal.ink),
		s.Hover(s.Background(pal.bg3)), s.Pressed(s.Background(pal.sel)))
}

// button draws the prototype's .btn: 34 high, a border, a quiet hover.
func button(text string, o btnOpt) mg.Element {
	small, dark := 0, 0
	if o.small {
		small = 1
	}
	if o.dark {
		dark = 1
	}
	b := mg.ButtonBase().Style(buttonStyles[o.kind][small][dark])
	switch {
	case o.label != "":
		b.Label(o.label)
	case text != "":
		b.Label(text)
	}
	if o.maxW > 0 {
		b.Style(s.MaxWidth(o.maxW))
	}
	if o.shrink {
		b.Style(s.MaxWidth(s.Percent(100)))
	}
	return b.Children(func() {
		if o.icon != nil {
			mg.Icon(o.icon).Style(s.FontSize(iconBody))
		}
		if text == "" {
			return
		}
		t := mg.Text(text)
		if o.maxW > 0 || o.shrink {
			t.Style(s.SingleLine(true), s.MinWidth(0)).TruncateMiddle().TooltipTruncated()
		} else {
			t.Style(s.NoWrap(true))
		}
	})
}

// segmented is a segmented control with the chosen segment raised from a
// tinted track, its label darker than the others.
func segmented(selected *mg.Signal[int], labels ...string) mg.Element {
	parts := mg.SegmentedBase(selected)
	return parts.Group.Style(segTrack).Children(func() {
		for _, label := range labels {
			parts.Segment().Style(segment).Children(func() {
				mg.Text(label).Style(s.SingleLine(true))
			})
		}
	})
}

var (
	segTrack = s.Of(s.Align(s.Stretch), s.Padding(2), s.Gap(2), s.Radius(rControl), s.Background(pal.segTrack))
	segment  = s.Of(s.Padding(4, sp3), s.Radius(rSmall), s.FontSize(fsBody), s.FontWeight(fwMedium), s.TextColor(pal.ink2), fade,
		s.Hover(s.TextColor(pal.ink)),
		s.Checked(s.Background(pal.segOn), s.TextColor(pal.ink), s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: pal.shadowHi})))
)

// ringInside draws e's focus ring inside its edge rather than around it,
// for an element in what clips its surroundings, as a list that scrolls,
// and returns e.
func ringInside(e mg.Element) mg.Element { return e.FocusRingOffset(-focusRing) }

// linkButton is the prototype's .link: accent text that underlines on hover.
func linkButton(text string) mg.Element {
	return mg.ButtonBase().Label(text).Group().Children(func() {
		mg.Text(text).Style(linkText)
	})
}

// quietButton is a text button in the secondary ink.
func quietButton(text string) mg.Element {
	return mg.ButtonBase().Label(text).Group().Children(func() {
		mg.Text(text).Style(quietText)
	})
}

var (
	linkText  = s.Of(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.accentInk), s.GroupHover(s.Underline(true)))
	quietText = s.Of(s.FontSize(fsSmall), s.FontWeight(fwMedium), s.TextColor(pal.ink2), s.GroupHover(s.TextColor(pal.ink), s.Underline(true)))
)

// dot is the prototype's 8-pixel status dot. A dot that changes color, as
// a phone's from working to waiting, fades to it; live ones pulse while
// live says so.
func dot[V s.ColorValue](col V, live func() bool) mg.Element {
	return mg.Box().Style(s.Size(8), s.NoShrink(true)).Children(func() {
		mg.DynamicOn(live, func(on bool) {
			d := mg.Box().Style(dotStyle, s.Background(col))
			if on {
				d.Style(mg.LiveOpacity(mg.Keyframes([]mg.Keyframe{{Value: 1}, {At: 800 * time.Millisecond, Value: 0.35, Ease: mg.EaseInOut}},
					mg.KeyframeOptions{Repeat: mg.RepeatForever, Alternate: true})))
			}
		})
	})
}

// still is the live of a dot that never pulses.
func still() bool { return false }

var dotStyle = s.Of(s.Size(8), s.Radius(4), mg.Animate(&mg.Transition{Colors: true, Animation: mg.Animation{Duration: motionMove, Oklab: true}}))

// hollowDot is the offline dot: a ring.
func hollowDot() mg.Element { return mg.Box().Style(hollow) }

var hollow = s.Of(s.Size(8), s.Radius(4), s.BorderWidth(1.5), s.BorderColor(pal.ink3), s.NoShrink(true))

// sectionLabel is the heading of a section of a panel or a list.
func sectionLabel(text string) mg.Element {
	return mg.Text(text).Style(eyebrow, s.Margin(0, 0, sp2, 0))
}

// toggle is the prototype's switch: 36 × 20, the knob sliding across.
func toggle(on *mg.Signal[bool], label string) mg.Element {
	return mg.SwitchBase(on).Label(label).Style(switchTrack).Children(func() {
		mg.Box().Style(switchKnob, s.When(on, s.X(16)))
	})
}

var (
	switchTrack = s.Of(s.Width(36), s.Height(20), s.Radius(999), s.NoShrink(true), s.Padding(2),
		s.Background(pal.line2), s.Checked(s.Background(pal.accentBtn)),
		mg.Animate(&mg.Transition{Colors: true, Animation: mg.Animation{Duration: motionMove, Oklab: true}}))
	switchKnob = s.Of(s.Size(16), s.Radius(8), s.Background(pal.white),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.25)}),
		mg.Animate(&mg.Transition{Pose: true, Animation: mg.Animation{Duration: 150 * time.Millisecond}}))
)

// appIcon is the letter icon of an app in Activity and Settings.
func appIcon(name string, size, radius, font float32, col string) mg.Element {
	if col == "" {
		col = appColor(name)
	}
	letter := "?"
	if name != "" {
		letter = string([]rune(name)[:1])
	}
	return mg.Box().Style(s.Size(size), s.Radius(radius), s.Background(s.Hex(col)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
		Children(func() {
			mg.Text(letter).Style(s.FontSize(font), s.FontWeight(fwBold), s.TextColor(pal.white))
		})
}

// The looks of what sits over the page and of what is raised a little.
var (
	// floating lifts an element that floats over the page: a banner, a
	// popover, the phone's keys.
	floating = s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: pal.shadowLo}, s.BoxShadow{Y: 10, Blur: 30, Color: pal.shadowHi})
	// raised lifts a card a little off the panel it sits on.
	raised = s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: pal.lift}, s.BoxShadow{Y: 2, Blur: 8, Color: pal.liftLo})
	// card is a card on a wing: the right panel's tasks, a tile.
	card = s.Of(raised, s.Background(pal.card), s.BorderWidth(1), s.BorderColor(pal.line), s.Radius(rCard))
	// groupBox is a rounded group of rows on a page, as the system's
	// settings draw theirs. Its rows separate with groupRow.
	groupBox = s.Of(s.Background(pal.group), s.BorderWidth(1), s.BorderColor(pal.line), s.Radius(rCard), s.Overflow(s.Clip))
	// popPanel is a drawn popover, as the prototype's .pop.
	popPanel = s.Of(floating, s.Background(pal.panel), s.BorderWidth(1), s.BorderColor(pal.line2), s.Radius(rCard), s.Padding(6))
)

// group is a group of rows (groupBox).
func group() mg.Element { return mg.Column().Style(groupBox) }

// groupRow pads a row of a group and draws the line under it, inset from
// both sides, unless it is the last.
func groupRow(row mg.Element, last bool) mg.Element {
	row.Style(s.Padding(sp3, sp4), s.MinHeight(48))
	if !last {
		row.DrawOver(func(pt *mg.Painter, r mg.Rect) {
			pt.Fill(mg.Rect{X: r.X + sp4, Y: r.Y + r.H - 1, W: r.W - 2*sp4, H: 1}, pal.line, 0)
		})
	}
	return row
}

// sheet is a dialog over the window, with the app's corners, padding and
// shadow: the backdrop fades in, and the dialog with it, rising a little
// and growing from just under its size.
func sheet(open *mg.Signal[bool], fn func()) {
	size := mg.Current().Size()
	mg.DialogBase(open, func(back, panel mg.Element) {
		back.Style(s.Background(s.RGBA(0, 0, 0, 0.32)))
		panel.Style(sheetPanel,
			s.MaxWidth(func() s.Length { return s.Px(size.Get().Width - 2*sp6) }),
			s.MaxHeight(func() s.Length { return s.Px(size.Get().Height - 2*sp6) }))
		fn()
	})
}

var sheetPanel = s.Of(s.Padding(sp6), s.Gap(sp3), s.Radius(rSheet), s.Background(pal.panel), s.BorderWidth(1), s.BorderColor(pal.line),
	s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: pal.shadowLo}, s.BoxShadow{Y: 24, Blur: 60, Color: s.RGBA(0, 0, 0, 0.22)}),
	mg.Animate(&mg.Transition{Animation: mg.Animation{Duration: motionMove}}),
	s.Enter(s.Opacity(0), s.Y(8), s.Scale(0.98)))

// menuItem is the prototype's .mi row, its words in col, or the ink.
func menuItem(ic *mg.SVG, text string, col s.Color) mg.Element {
	if col == (s.Color{}) {
		col = pal.ink
	}
	return mg.ButtonBase().Label(text).Style(menuItemStyle, s.TextColor(col)).Children(func() {
		mg.Icon(ic).Style(s.FontSize(iconBody))
		mg.Text(text).Style(s.FontSize(fsBody))
	})
}

var menuItemStyle = s.Of(s.MinHeight(32), s.Padding(6, 10), s.Radius(rSmall), s.Gap(menuGap), s.Align(s.Center), s.Justify(s.Start), fade,
	s.Hover(s.Background(pal.bg3)), s.Focused(s.Background(pal.bg3)), s.Pressed(s.Background(pal.sel)))

// menuGap is the room between a menu row's icon and its words, and
// menuIndent the room before content that lines up with the words.
const (
	menuGap    = 10
	menuIndent = iconBody + menuGap
)

// menuText is the words of a menu row with a line under its name, as
// Work in background and Pause connection have: the name at the size of
// menuItem's, the line smaller and secondary.
func menuText(ic *mg.SVG, name, desc string, ink s.Color) {
	mg.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(menuGap), s.Align(s.Start)).Children(func() {
		// The icon sits beside the name, the first line.
		mg.Icon(ic).Style(s.FontSize(iconBody), s.TextColor(ink), s.Margin(1, 0, 0, 0))
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Text(name).Style(s.FontSize(fsBody), s.TextColor(ink))
			mg.Text(desc).Style(s.FontSize(fsCaption), s.LineHeight(1.4), s.TextColor(pal.ink2))
		})
	})
}

// spinner is the prototype's .spin: a ring with an accent arc, turning.
func spinner() mg.Element {
	return mg.Box().Style(s.Size(14), s.NoShrink(true)).Draw(func(pt *mg.Painter, r mg.Rect) {
		cx, cy, rad := r.X+7, r.Y+7, float32(6)
		var ring mg.Path
		ring.Circle(cx, cy, rad)
		pt.StrokePath(&ring, 2, pal.accentTint)
		from := float32(0)
		if !pt.ReduceMotion() {
			pt.AnimationFrameRate(30)
			from = float32(pt.Now().UnixMilli()%900) / 900
		}
		var arc mg.Path
		arc.Circle(cx, cy, rad)
		pt.StrokePath(arc.Trim(from, from+0.25), 2, pal.accent)
		if from+0.25 > 1 {
			var arc2 mg.Path
			arc2.Circle(cx, cy, rad)
			pt.StrokePath(arc2.Trim(0, from+0.25-1), 2, pal.accent)
		}
	})
}

// pickInk is on where tint, else off: a selected row's ink.
func pickInk(tint bool, on, off s.Color) s.Color {
	if tint {
		return on
	}
	return off
}
