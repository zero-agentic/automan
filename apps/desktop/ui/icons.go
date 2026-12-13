package ui

import (
	"embed"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/assets"
)

// The app's icons are MingCute's: the free set (icons/mingcute,
// Apache-2.0) and a few of MingCute Icons System Pro (icons/mingcute/pro,
// under the owner's license). Line icons at rest, and the same icon filled
// where a row or a tab is selected (icGridOn, …). They are drawn on one grid of sizes (iconMicro
// to iconHero) in the color of the text around them, which follows the
// theme. The keys of Android's navigation and the rotation picks keep
// glyphs of their own, drawn as the systems draw them.
//
//go:embed icons/mingcute/*.svg icons/mingcute/pro/*.svg
var mingcuteSVGs embed.FS

// mingcute returns the bundled MingCute icon of that name, as
// "settings_3_line", or "pro/eye_off_line" for one of the Pro set.
func mingcute(name string) *mg.SVG {
	b, err := mingcuteSVGs.ReadFile("icons/mingcute/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return mg.MustParseSVG(b)
}

// The sizes of icons, one grid for the app.
const (
	iconMicro = 12 // in a badge or a small round button
	iconSmall = 14 // beside a caption or a small line
	iconBody  = 16 // in a row, a button, a tab, a menu, beside body text
	iconLarge = 20 // on a key under the phone, a tile, a banner
	iconBig   = 24 // over the phone's screen, and on a small tile
	iconHero  = 28 // at the head of an empty or a blocking state
)

// icon makes a line icon from SVG path data, for the few glyphs of our
// own: 24-unit box, round caps and joins, and the stroke of MingCute's
// line icons.
func icon(body string) *mg.SVG {
	return mg.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	icGrid     = mingcute("grid_line")
	icPlus     = mingcute("add_line")
	icHistory  = mingcute("history_line")
	icSettings = mingcute("settings_3_line")
	icHand     = mingcute("hand_line")
	icBack     = icon(`<path d="M17 5 7 12l10 7z"/>`)
	icHome     = icon(`<circle cx="12" cy="12" r="7"/>`)
	icRecents  = icon(`<rect x="6" y="6" width="12" height="12" rx="2"/>`)
	// A robot that winks, apart from an agent's robot_line.
	icRPA      = icon(`<path d="M7.5 8h9a4 4 0 0 1 4 4v4a4 4 0 0 1-4 4h-9a4 4 0 0 1-4-4v-4a4 4 0 0 1 4-4z"/><path d="M9 13v2M16 12.6 14.4 14l1.6 1.4M8.5 8 6.8 4.6M15.5 8l1.7-3.4"/>`)
	icRPAOn    = icon(`<path fill="currentColor" stroke="none" fill-rule="evenodd" d="M7.5 7h9a5 5 0 0 1 5 5v4a5 5 0 0 1-5 5h-9a5 5 0 0 1-5-5v-4a5 5 0 0 1 5-5zM9 11.5a1 1 0 0 1 1 1v3a1 1 0 0 1-2 0v-3a1 1 0 0 1 1-1zM16.6 12a1 1 0 0 1 .1 1.4l-.8.6.8.6a1 1 0 1 1-1.3 1.5l-1.6-1.4a1 1 0 0 1 0-1.4l1.6-1.4a1 1 0 0 1 1.2.1z"/><path d="M8.5 8 6.8 4.6M15.5 8l1.7-3.4"/>`)
	icMoon     = icon(`<path d="M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5z"/>`)
	icMore     = mingcute("more_1_line")
	icCheck    = mingcute("check_line")
	icPerson   = mingcute("user_3_line")
	icLock     = mingcute("lock_line")
	icUnlock   = mingcute("pro/lock_open_line")
	icCable    = mingcute("pro/cable_line")
	icWifi     = mingcute("wifi_line")
	icWifiOff  = mingcute("wifi_off_line")
	icSearch   = mingcute("search_line")
	icPlay     = mingcute("play_line")
	icPause    = mingcute("pause_line")
	icCopy     = mingcute("copy_2_line")
	icExport   = mingcute("upload_2_line")
	icX        = mingcute("close_line")
	icChevL    = mingcute("left_line")
	icChevR    = mingcute("right_line")
	icChevU    = mingcute("up_line")
	icChevD    = mingcute("down_line")
	icAndroid  = mingcute("cellphone_line")
	icIphone   = mingcute("cellphone_2_line")
	icAlert    = mingcute("alert_line")
	icExpand   = mingcute("fullscreen_line")
	icEye      = mingcute("eye_2_line")
	icEyeOff   = mingcute("pro/eye_off_line")
	icCamera   = mingcute("camera_line")
	icMonitor  = mingcute("computer_line")
	icStop     = mingcute("stop_circle_line")
	icPanel    = mingcute("layout_right_line")
	icShield   = mingcute("shield_line")
	icSliders  = mingcute("settings_6_line")
	icInbox    = mingcute("inbox_line")
	icPlug     = mingcute("plugin_line")
	icServer   = mingcute("server_line")
	icImport   = mingcute("download_2_line")
	icTasks    = mingcute("task_line")
	icDatasets = mingcute("table_2_line")
	icNumber   = mingcute("hashtag_line")
	icText     = mingcute("text_line")
	icBool     = mingcute("checkbox_line")
	icSparkle  = mingcute("sparkles_line")

	icVideo     = mingcute("video_line")
	icPrivacy   = icEyeOff
	icPrivacyOn = mingcute("pro/eye_off_fill")
	icRotate    = mingcute("rotate_to_horizontal_line")
	icLayer     = mingcute("layer_line")
	icDelete    = mingcute("delete_2_line")
	icRetry     = mingcute("refresh_2_line")
	icWindow    = mingcute("external_link_line")
	icPin       = mingcute("pin_line")
	icPinOn     = mingcute("pin_fill")
	icRobot     = mingcute("robot_line")
	icBrain     = mingcute("brain_line")
	icQuote     = mingcute("quote_left_line")
	icCalendar  = mingcute("calendar_line")
	icClock     = mingcute("time_line")
	icAttach    = mingcute("attachment_line")
	icSkill     = mingcute("magic_2_line")
	icGuide     = mingcute("book_2_line")
	icSendUp    = mingcute("arrow_up_line")
	icStopBox   = mingcute("stop_line")
	icPicture   = mingcute("pic_line")
	icBulb      = mingcute("bulb_line")
	icForbid    = mingcute("forbid_circle_line")
	icGauge     = mingcute("dashboard_2_line")
	// The permission modes Rules, Auto and Full access (Read only: icEye).
	icModeRules = mingcute("safety_certificate_line")
	icModeAuto  = mingcute("flash_line")
	icModeFull  = mingcute("safe_alert_line")

	// Filled, for a selected row or tab.
	icGridOn     = mingcute("grid_fill")
	icHistoryOn  = mingcute("history_fill")
	icSettingsOn = mingcute("settings_3_fill")
	icAndroidOn  = mingcute("cellphone_fill")
	icPlugOn     = mingcute("plugin_fill")
	icServerOn   = mingcute("server_fill")
	icShieldOn   = mingcute("shield_fill")
	icSlidersOn  = mingcute("settings_6_fill")
	icDatasetsOn = mingcute("table_2_fill")
	icInboxOn    = mingcute("inbox_fill")

	logo = mg.MustParseSVG(assets.Logo)
)

// The logos of the providers Settings › Providers lists, as LobeHub Icons
// draw them (icons/providers/README.md), drawn in their own colors.
//
//go:embed icons/providers/*.svg
var providerSVGs embed.FS

// providerLogos are the logos by the providers' IDs, the services of ai.
// A provider of the person's own has none and shows its letter.
var providerLogos = func() map[string]*mg.SVG {
	files := map[string]string{
		"anthropic": "anthropic", "openai": "openai", "deepseek": "deepseek", "gemini": "gemini",
		"kimi-cn": "kimi", "kimi-intl": "kimi", "openrouter": "openrouter",
		"qwen-cn": "qwen", "qwen-intl": "qwen", "siliconflow-cn": "siliconflow", "siliconflow-intl": "siliconflow",
		"volcengine-ark": "volcengine", "glm-cn": "zhipu", "glm-intl": "zhipu",
		"ollama": "ollama", "lm-studio": "lmstudio",
	}
	logos := map[string]*mg.SVG{}
	for id, name := range files {
		b, err := providerSVGs.ReadFile("icons/providers/" + name + ".svg")
		if err != nil {
			panic(err)
		}
		logos[id] = mg.MustParseSVG(b)
	}
	return logos
}()
