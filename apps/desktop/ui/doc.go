// Package ui is Automan's desktop client, drawn with MyGo's native UI: the
// phones in a sidebar, the selected phone's live mirror, what needs the
// person, the running tasks, Activity, Settings and Add phone, plus a
// floating approval panel, a menu bar flyout, a global Stop all shortcut
// and notifications. It talks to the gateway only through gateway.API.
//
// Views run once, as MyGo 1.0's do, and follow signals:
//
//   - What the gateway shows is app.gw, a store that load reconciles by
//     key on the main thread; views read its parts (app.devices,
//     app.tasks, app.needs) with Get, Select or ForStore, and code that
//     acts reads them with Peek.
//   - What several windows, the menus or the tray read is a signal on app:
//     the page, the phone selected, the settings.
//   - What one screen alone keeps while it shows (a field being typed, a
//     menu open, a step of a form) is made in its component and goes with
//     it, as below.
//   - Goroutines change signals through post, which runs on the main
//     thread.
//
// A row that renames a phone keeps its own state:
//
//	func (a *app) renameRow(d gateway.DeviceView) {
//		editing := mg.NewSignal(false)
//		name := mg.NewSignal(d.Info.Name)
//		mg.Show(editing, func() {
//			mg.TextInput(name).OnSubmit(func() {
//				a.rename(d.Info.ID, name.Peek())
//				editing.Set(false)
//			})
//		}, func() {
//			mg.Text(name).OnClick(func() { editing.Set(true) })
//		})
//	}
//
// Colors are the palette's (pal), pairs that follow the window's theme
// without a binding; looks shared by screens are bundles in style.go and
// motion.go.
package ui
