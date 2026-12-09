# On-phone tasks on a background screen, without Wireless debugging

The background screen over Wireless debugging ([android-wadb.md](android-wadb.md)) needs a pairing, Wi-Fi, and Wireless debugging turned on again after each restart. On Android 16 and later there is a second route to a display that an ordinary app can start apps on, read and touch: Android's overlay display, once the person grants Automan one permission from a computer.

## The route

Android's developer option **Simulate secondary displays** is the global setting `overlay_display_devices`: `<width>x<height>/<dpi>`, with optional flags. With `own_content_only` the display Android adds is:

| Property | Value |
| --- | --- |
| Type, flags | `OVERLAY`, `FLAG_TRUSTED`, `FLAG_PRESENTATION`, not `FLAG_PRIVATE`; `canHostTasks true` (without the flag it mirrors the main display and cannot host tasks) |
| Starting apps | Trusted and public: an ordinary app may start activities there with `ActivityOptions.makeBasic().setLaunchDisplayId(id)` |
| Accessibility | From Android 16: `getWindowsOnAllDisplays()` lists it (with `flagRetrieveInteractiveWindows`), `takeScreenshot(displayId)` captures it, `GestureDescription.Builder.setDisplayId(id)` touches it |
| Shown | By Android, in a floating window the person can move: half size, 80 % opaque. Touches on it do not reach the display |
| Lock | The display follows the main display: off and behind the keyguard while the phone is locked (AOSP `OverlayDisplayWindow`, `KeyguardDisplayManager`) |
| Name | Translated ("Overlay #1", "Superposition n° 1"): never matched by name |
| Closing | Emptying the setting removes the display; Android moves its tasks to the bottom of the main display's stack, under what the person sees |

The permission, once, from a computer; nothing stays connected:

```sh
adb shell pm grant app.automan.companion android.permission.WRITE_SECURE_SETTINGS
```

(`app.automan.companion.dev` for a debug build.) It survives restarts and updates; uninstalling or `pm revoke` takes it away.

A force stop with a display open leaves Android's window up; on Android 16 it also turns the accessibility service off, and the service empties the setting when it starts again. The person can close it in Developer options › Simulate secondary displays › None.

### The back trap

`performGlobalAction(GLOBAL_ACTION_BACK)` goes to the main display, the person's, even while accessibility reports the focus on the overlay display (Pixel 10a, Android 17). Back there is the app's own back or up button, or a tap outside an open menu. The companion refuses `global` `back` on the overlay display with `unsupported`.

### Android 16 and later

Through Android 15, `AccessibilityManagerService.isValidDisplay()` returns false for every `Display.TYPE_OVERLAY` display (android13-release to android15-release); android16-release is the first without that check. Before, `tree` on the display ends in `unsupported` while Android's window still covers the person's screen, so the companion offers `overlay_display` from API 36 only (`OverlayDisplays.MIN_SDK`).

## Measurements

| Where | What | Result |
| --- | --- | --- |
| Pixel 10a, Android 17 | `720x1616/320,own_content_only` | `OVERLAY`, trusted, presentation; without `own_content_only` it mirrors the main display, `canHostTasks false` |
| Same | Clock started there with `setLaunchDisplayId` from an ordinary app; observe, tap, swipe, capture through accessibility | All worked, another app staying on the main display |
| Same | Global back with the focus reported on the overlay display | Went to the main display |
| Same | Setting emptied | Display gone, its task at the bottom of the main display's stack |
| Emulator `sdk_gphone64_arm64`, Android 17 (API 37), `overlaycheck` | Open at 1080×2424, 420 dpi | Display 3 in 122–245 ms, trusted, not private; `type OVERLAY`, `FLAG_PRESENTATION, FLAG_OWN_CONTENT_ONLY, FLAG_TRUSTED`, `canHostTasks true`; Android's window 540×1212, alpha 0.8 |
| Same | Settings started there | 39–99 ms; Settings' task on display 3, home screen still on display 0 |
| Same | `tree` of display 3 | 44 nodes within 0.5 s (the first read can be the one-node splash screen) |
| Same | `screenshot` of display 3 | 1080×2424 JPEG in 170 ms |
| Same | Swipe on display 3 | 310 ms |
| Same | `global` `back` on display 3 | `unsupported` |
| Same | Close | Setting empty, display gone; Settings' task at the bottom of display 0 |
| Emulator `sdk_gphone64_arm64`, Android 16 (API 36, `google_apis`), `overlaycheck`, twice | Whole check | `ping` lists `overlay_display`; open at 1080×2400, 420 dpi in 161 / 122 ms; launch 23 / 20 ms; `tree` 37 / 43 nodes in 923 / 451 ms; `screenshot` 226 / 132 ms; swipe 327 / 338 ms; back refused; close 32 ms |
| Same | `dumpsys` with the display open | `type OVERLAY`, same flags; Settings resumed on display 3, launcher on 0. `DisplayInfo` reads `canHostTasks false`, yet the launch landed there and accessibility read it |
| Same | `am force-stop` with the display open | Setting and display stayed, the accessibility service was turned off; once on again it emptied the setting |

Not measured: real phones other than the Pixel 10a, other makers' phones, the phone locked or its screen off with the display open, the keyboard on the display, apps that refuse secondary displays, battery cost.

## What is built

| Part | Where | What it does |
| --- | --- | --- |
| Overlay display | `OverlayDisplay.kt` | `available()`: Android 16, the permission and the person's switch (a file, `overlay_display_off`, which the screens' process writes). `open(w, h, dpi)` writes `<w>x<h>/<dpi>,own_content_only` only while the setting is empty or Automan's (else `busy`), then waits up to 5 s for a new public presentation display (`OverlayDisplays.added`). `close()` empties the setting only while it holds Automan's value; the `close` op then waits up to 3 s until the display is gone. Automan's value is kept in its preferences before the write; the service empties it on connect (`cleanUp`) and on shutdown |
| Protocol | `RequestHandler`, `Actions` | `overlay_display` (`open`, `close` with the display's id, `state` with `available`, `busy`, `display`), own uid only, builds that run tasks on the phone; `launch` takes `display` and answers where the app's window landed within 2 s; `global` `back` there answers `unsupported` |
| Go client | `internal/driver/android/companion/overlay.go` | `OpenOverlayDisplay`, `OverlayDisplayState`, `CloseOverlayDisplay`, `Launch(ctx, pkg, display)` returning the landed display |
| Check | `internal/driver/android/companion/cmd/overlaycheck` | The whole path as the app's uid (`run-as`, debug build): open, launch, read, capture, swipe, back refused, close |
| Tests | `OverlayDisplaysTest.kt`, `companion/overlay_test.go` | The setting's value and Android's limits, finding the new display, the client's requests, errors and landing |

## Task flow

Decisions: route order Wireless debugging, then the overlay display, then the phone's own screen; Take over moves the task's apps to the phone's own screen, where the task continues; the person's switch is on once granted and turned off on the setup screen.

| Part | Where | What it does |
| --- | --- | --- |
| Shared display parts | `internal/driver/android/local/display.go` | `display`: Observe with `launchGrace`, taps, swipes, typing, settling, apps. Each kind implements `displayRoute` (`nudge`, `key`) |
| Route | `local.Device.OpenBackground` | Wireless debugging while on and `Shell.Client` connects; else the overlay display while available; else `ErrUnsupported`. Availability is the app's `state`, asked in `Provider.List` on Android 16+ (in the background, one ask at a time), after open and after close; `BackgroundSupported` and `BackgroundByDefault` read only that |
| Overlay background | `local/overlay.go`, `OverlayBackground` | Opens at the main display's size; refused while locked, and with `busy`; an open the call gave up on is closed again. Launch on the display; one that lands on display 0 is `ErrUnsupported` (the gateway moves the task to the phone's own screen). Nudge: the second start only. Enter on the display; back, home and recents `ErrUnsupported`. A read that finds the display gone or the phone locked ends it (`driver.Ender`). No stream, touch or screenshot. `MoveAppsToMain`: with an app in front, closes the display and starts that app on display 0 |
| Gateway | `Gateway.TakeOverToOwnScreen` | Pauses the agent (`takeOver`), then moves the apps and leaves the display, the step `moveForHandoff` shares (`moveToOwnScreen`). The agent's next result says the task moved |
| Core | `internal/standalone` | `state.background_route`: the open background's route, `""` while none is open. On `overlay`, `video` and `touch` answer `no_display`, and `takeover` calls `TakeOverToOwnScreen` |
| Pill | `Overlays.kt` | On `overlay`: Take over and Stop. A task the person took over without the floating window: "You have control", Hand back and Stop. The screen is kept on. The floating window shows on `display` only |
| Setup | `BackgroundActivity.kt` | Android 16+: "Without Wireless debugging": the grant, Copy command (the `pm grant` line), the switch |
| Settings | `SettingsActivity.kt` | Background screen: Wireless debugging, Overlay display or Off |
| Tests | `local/overlay_test.go`, `standalone/display_test.go`, `gateway/handoffmove_test.go` | Fall-through, busy, locked, keys, landing, ended, moving the apps; the route in the state, no window on `overlay`; Take over to the own screen |

## Left

Owner checks on a real Android 16+ phone: open, launch, read, tap, type, close; `should_show_system_decorations` (back button, keyboard on the display or on the person's screen); an app that refuses secondary displays; an app already open on the main screen; the person typing while the agent taps; lock and screen timeout mid-task; Take over and handoff raising the front app, including one without a launcher activity; force stop and reboot cleanup; other makers' phones.

## Security

`WRITE_SECURE_SETTINGS` lets an app change any global and secure setting. Every build declares it; the declaration does nothing until the person grants it from a computer with USB debugging. Automan writes only `overlay_display_devices`, only when its own core asks over its own uid's connection, and never over a value the person set. It never asks for the grant by itself and does not use it to turn Wireless debugging on ([android-wadb.md](android-wadb.md#security)).
