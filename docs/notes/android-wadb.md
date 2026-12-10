# On-phone tasks on a background screen, over Wireless debugging

Automan on an Android phone can run its own tasks on a hidden second screen (a virtual display) and show it in a small floating window, so the person keeps using the phone meanwhile. An ordinary app cannot start other apps on a display of its own ([below](#why-the-shell-user)), so Automan gets the shell user's privileges the way Automan on a computer has them: it pairs with the phone's own Wireless debugging and runs the scrcpy server's background display from that connection. The feature is off by default, works on Android 13 and later, and is turned on in Settings › Background screen. Without it, or when it cannot connect, tasks run on Android's overlay display where the person set that up (Android 16 and later, [android-overlay-display.md](android-overlay-display.md)), else on the main screen through the accessibility service.

## Parts

| Part | Where | What it does |
| --- | --- | --- |
| adb client | `internal/driver/android/wadb` | Pairing (TLS 1.3 + SPAKE2 over edwards25519, then the PeerInfo exchange under HKDF/AES-GCM), and the adb transport over TLS (CNXN, STLS, TLS, CNXN; streams with OPEN/OKAY/WRTE/CLSE). `adb.Client.Direct` gives the existing adb code (push, shell, forward) a connection to it. The RSA key lives in the core's home in the app's private files (`files/.automan/phones/wireless-debugging/adbkey.pem`, 0600) |
| Manager | `wadb/manager.go` | The setting (`wadb.json`): on/off, paired, the port. Status off, unpaired, no_port, ready, connected, refused, failed. Connects only while on and a task needs it; `SetOn(false)` closes the connection at once |
| Background display | `internal/driver/android/local/background.go` | With a shell and SDK ≥ 33 and a companion that knows displays, `OpenBackground` starts the scrcpy server's virtual display (1280 max, 30 fps, 4 Mbps, no system decorations, IME on the display) with the task's app. Reads, taps and SetText go through the accessibility service with the display id; keys and the person's touches through scrcpy's injection. For 10 s after a launch (`launchGrace`) a read the service cannot answer yet counts as an empty display, nudged with a no-op key and a second start of the app, as desktop Automan does |
| Core | `internal/standalone/display.go` | Control commands `shell` (on, off, port, pair, forget), `video`, `takeover`, `handback`, `touch`; `state.shell`, `state.background` and `state.background_route` |
| Setup screen | `BackgroundActivity`, `Pairing`, `AdbServices` | Explains the feature, asks for the person's yes, links to Developer options and Wireless debugging, takes the pairing code from a notification's reply box or its own field, shows the status |
| Port | `Overlays` + `AdbServices` | While the feature is on, the service process looks for this phone's `_adb-tls-connect._tcp` record (DNS-SD) and tells the core its port, or 0 when none is found in 5 s. A record counts only when its host is one of the phone's addresses and adbd answers on that port on loopback (checked off NSD's thread): emulators sharing netsim's Wi-Fi share an address, and a record can outlive Wireless debugging. The pairing port is not probed, since a stray connection could use up the pairing dialog's one attempt |
| Floating window | `AgentWindow` | The display's live picture (MediaCodec on a SurfaceView); small: Larger and Stop; large: Smaller, Take over/Hand back, Stop |
| Check | `internal/driver/android/local/cmd/bgcheck` | Runs the whole path on a phone from the shell user, with a key already paired. On an emulator SELinux stops the shell user from opening the app's companion socket, so it needs `setenforce 0` there; inside the app this does not apply |

## The person's steps

1. Settings › Background screen › Use the background screen. A dialog says what Wireless debugging gives Automan and what Automan uses it for; Turn on is the person's yes.
2. Developer options: the row opens them, or About phone when they are off (seven taps on Build number). Automan never turns them on.
3. Wireless debugging: the row opens Developer options scrolled to it (`:settings:fragment_args_key` = `toggle_adb_wireless`). The person turns it on.
4. Pair Automan: Automan asks for the notification permission (Android 13), starts looking for `_adb-tls-pairing._tcp`, posts a notification with a reply box, and opens Wireless debugging. The person taps Pair device with pairing code and types the six digits into the notification without leaving the dialog. Without notifications the code goes into the screen's own field, in split screen. The core pairs (`shell op pair`), and the notification says how it went.

From then on the status reads Ready or Connected. When Wireless debugging goes off (reboot, another Wi-Fi), the port disappears, the status reads "Wireless debugging is off", and tasks run on the main screen until the person turns it on again; nothing is turned on for them. Forget pairing deletes Automan's key (the phone's own list of paired devices is the person's to clear).

## During a task

The core uses the background display when the feature is on and connected, and the phone qualifies; otherwise the overlay display when it is available, else the main screen. `state.background_route` `display` tells the service to show the floating window while the task runs. The window plays the core's `video` command: one JSON line (`{"ok":true,"video":{"codec","width","height"}}`), then frames, each a 12-byte big-endian header (PTS in µs with bit 63 = config and bit 62 = key frame; length) and the data. `no_display` means the task has not opened its display yet: the window tries again each second; `own_screen` means the task runs on the main screen after all, and the window goes away for that task.

Approvals and handoffs show on the card as on the main screen. Tapping the picture while Automan works takes the task over (the tap does not press anything); the window grows (and returns to its earlier size after Hand back), and the person's touches on it go to the background display as `touch` commands on one connection kept open (moves that pile up are dropped). Hand back gives it back; Stop stops the task. The person's own use of the main screen does not pause a task on the background display (the gateway's `byInput` rule for background leases). The window's views are sensitive and its rect goes to OwnUI, like the pill and the card, so agents can neither read nor press it.

## Android versions

| Android | Result |
| --- | --- |
| 16 (API 36), emulator | End to end in the app (setup, pairing from the notification, a task on the hidden display, take over, hand back, Stop, turning it off) and with `bgcheck`: display opened with Settings in 1.3 s, tap 54 ms, Back 435 ms, H.264 576×1280 at ~40 packets/s |
| 13–15 | Not run. Virtual displays with `new_display` and the companion's display reads need 13 (`MIN_SDK`); 14 gives a display its own focus, which keeps the person's keyboard on the main screen |
| 11–12 | Wireless debugging exists, but scrcpy's `new_display` and the accessibility reads per display don't: the setting says it needs 13 |
| 17 | Stops a background display while the screen is off; desktop Automan keeps the phone awake with its screen dark for it. Not checked for the phone's own core |
| Real phones | Not run. Xiaomi's HyperOS drops injected input on background displays (desktop issue #48); taps go through the accessibility service, but the person's touches on the window go through scrcpy injection and may not work there |

## Why the shell user

An ordinary app cannot run other apps on a display of its own. From AOSP (`ActivityTaskSupervisor.isCallerAllowedToLaunchOnDisplay`), a start with `ActivityOptions.setLaunchDisplayId` is allowed only when the caller holds `INTERNAL_SYSTEM_WINDOW`, or, on an untrusted display, the activity declares `allowEmbedded` and the caller holds `ACTIVITY_EMBEDDING` or already has a window there. A trusted display needs `ADD_TRUSTED_DISPLAY`. All three are signature permissions the shell user has and apps do not.

Measured with a probe app on the Android 16 emulator:

- `createVirtualDisplay` gives a private, untrusted display (`canHostTasks false`); `VIRTUAL_DISPLAY_FLAG_PUBLIC`, or a MediaProjection display after Share entire screen, is public and still untrusted; `VIRTUAL_DISPLAY_FLAG_TRUSTED` throws `Requires ADD_TRUSTED_DISPLAY`.
- Starting Settings, or the app's own `allowEmbedded` activity, on any of them: `Permission Denial`.
- Accessibility leaves private displays out: not in `getWindowsOnAllDisplays`, `takeScreenshot` fails (invalid display), gestures are cancelled. Public displays are read and touched like the main one.
- `adb shell am start --display <id>` from the shell puts Settings on the app's private display, and the app reads it from its own `ImageReader`.

Ruled out: `ActivityView`/`TaskView` (system only), `VirtualDeviceManager` (`CREATE_VIRTUAL_DEVICE`), and Android 17's Computer Control (`ACCESS_COMPUTER_CONTROL`, OEM-preloaded assistants only). Products that run a second display on the phone (Mika, ClosePaw, DroidOS) all get the shell user first, through Wireless debugging, Shizuku or root.

## Security

While the feature is on, Automan can hold a connection with the shell user's rights: it could install apps, read logs and grant permissions. What it does with it:

- push the scrcpy server jar to `/data/local/tmp` and run it with `app_process`, with options for a virtual display and the task's app;
- read that server's video and send it keys and the person's touches.

Nothing else goes over the connection, and the setup screen and the consent dialog say so. The connection is opened when a task needs the display and closed when the feature is turned off (`Manager.SetOn(false)`, tested in `TestManagerPairConnectAndOff`). The key stays in the app's private storage and never leaves the phone; Forget pairing deletes it. Pairing only accepts records whose host is one of the phone's own addresses, so another phone's pairing dialog on the same Wi-Fi is never used. The pairing notification's reply goes to an explicit, unexported receiver.

Decision: Automan does not use `WRITE_SECURE_SETTINGS`, which the overlay display route asks the person to grant, to turn Wireless debugging back on after a reboot. Turning a system setting on is the person's to do.

## Left

- The floating window cannot be dragged; it sits at the top right (small) or top centre (large).
- NSD discovery runs in the service while the feature is on; its battery cost was not measured.
- Android 13–15 emulators and real phones untested; the Japanese and Chinese strings want a native read.
- The pill keeps reading "Working · <last step>" while the person has the task (as on the main screen); the window says "You have control".
- The setup screen's own pairing-code field (without notifications) was not driven; the notification reply was.
