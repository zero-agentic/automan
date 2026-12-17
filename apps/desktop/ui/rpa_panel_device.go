// The fields of a device action step: what phone_device changes, and how
// the step reads in the list.

package ui

import (
	"maps"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// deviceFields are the fields of the action step get reads, at the line at
// r, each an arg of phone_device; upd edits the step.
func (ed *rpaEditor) deviceFields(r spec.Ref, get func(spec.Flow) spec.Step, upd func(spec.Flow, func(*spec.Step)) spec.Flow) {
	args := func(f spec.Flow) map[string]any { return rpaDeviceArgs(get(f).Action) }
	put := func(f spec.Flow, k string, v any) spec.Flow {
		return upd(f, func(st *spec.Step) {
			a := maps.Clone(rpaDeviceArgs(st.Action))
			if a == nil {
				a = map[string]any{}
			}
			if v == nil {
				delete(a, k)
			} else {
				a[k] = v
			}
			if len(a) == 0 {
				a = nil
			}
			st.Action = &spec.Action{Tool: spec.DeviceTool, Args: a}
		})
	}
	str := func(f spec.Flow, k string) string { v, _ := args(f)[k].(string); return v }
	set := func(k string) func(spec.Flow, string) spec.Flow {
		return func(f spec.Flow, v string) spec.Flow {
			if v == "" {
				return put(f, k, nil)
			}
			return put(f, k, v)
		}
	}
	// The first field is the line's own, which a problem with the step
	// goes to.
	choice(ed, r, locales.GwSwitchRotation(), append([]string{""}, spec.Rotations...), rpaRotationName,
		func(f spec.Flow) string { return str(f, "rotation") }, set("rotation"))
	segments(ed, r.AtField("action.appearance"), locales.GwSwitchAppearance(), append([]string{""}, spec.Appearances...),
		[]string{locales.RpaDeviceKeep(), locales.GwValueLight(), locales.GwValueDark()},
		func(f spec.Flow) string { return str(f, "appearance") }, set("appearance"))
	ed.location(r.AtField("action.location"), func(f spec.Flow) any { return args(f)["location"] },
		func(f spec.Flow, v any) spec.Flow { return put(f, "location", v) })
	segments(ed, r.AtField("action.fold"), locales.GwSwitchFold(), append([]string{""}, spec.Folds...),
		[]string{locales.RpaDeviceKeep(), locales.GwValueFoldClosed(), locales.GwValueFoldHalf(), locales.GwValueFoldOpen()},
		func(f spec.Flow) string { return str(f, "fold") }, set("fold"))
	choice(ed, r.AtField("action.reset"), locales.RpaFieldReset(), append([]string{""}, spec.DeviceResets...), rpaResetName,
		func(f spec.Flow) string { return strings.Join(rpaStrings(args(f)["reset"]), ",") },
		func(f spec.Flow, v string) spec.Flow {
			if v == "" {
				return put(f, "reset", nil)
			}
			return put(f, "reset", strings.Split(v, ","))
		})
}

// location is the field at ref of a place as latitude, longitude. What
// does not read as one shows red while typed and goes back to the place
// held as the field loses the focus.
func (ed *rpaEditor) location(ref spec.Ref, get func(spec.Flow) any, set func(spec.Flow, any) spec.Flow) {
	show := func(f spec.Flow) string {
		lat, lng, ok := rpaLatLng(get(f))
		if !ok {
			return ""
		}
		return strconv.FormatFloat(lat, 'f', -1, 64) + ", " + strconv.FormatFloat(lng, 'f', -1, 64)
	}
	sig := ed.text(ref, show, func(f spec.Flow, v string) spec.Flow {
		if strings.TrimSpace(v) == "" {
			return set(f, nil)
		}
		lat, lng, ok := rpaParseLatLng(v)
		if !ok {
			return f
		}
		return set(f, map[string]any{"latitude": lat, "longitude": lng})
	})
	invalid := func() bool {
		v := sig.Get()
		_, _, ok := rpaParseLatLng(v)
		return strings.TrimSpace(v) != "" && !ok
	}
	label := locales.GwSwitchLocation()
	rpaField(label, nil, func() {
		in := ed.input(ref, label, locales.RpaHintLatLng(), sig)
		in.Style(s.When(invalid, rpaInputBad))
		in.OnFocus(func(on bool) {
			if on {
				return
			}
			ed.hist.Settle()
			if invalid() {
				sig.Set(show(ed.flow.Peek()))
			}
		})
	})
}

// rpaDeviceArgs are the args of a, an action step's call, when it calls
// phone_device.
func rpaDeviceArgs(a *spec.Action) map[string]any {
	if a == nil || a.Tool != spec.DeviceTool {
		return nil
	}
	return a.Args
}

// rpaDeviceSummary is what a device action changes, as the list says it.
func rpaDeviceSummary(a *spec.Action) []rpaArg {
	args := rpaDeviceArgs(a)
	w := func(s string) rpaArg { return rpaArg{s, rpaArgWord} }
	var out []rpaArg
	if v, _ := args["rotation"].(string); v != "" {
		out = append(out, w(locales.GwSwitchRotation()), rpaValue(rpaRotationName(v)))
	}
	if v, _ := args["appearance"].(string); v != "" {
		out = append(out, w(locales.GwSwitchAppearance()), rpaValue(rpaAppearanceName(v)))
	}
	if lat, lng, ok := rpaLatLng(args["location"]); ok {
		out = append(out, w(locales.GwSwitchLocation()), rpaValue(strconv.FormatFloat(lat, 'f', -1, 64)+", "+strconv.FormatFloat(lng, 'f', -1, 64)))
	}
	if v, _ := args["fold"].(string); v != "" {
		out = append(out, w(locales.GwSwitchFold()), rpaValue(rpaFoldName(v)))
	}
	if v := rpaStrings(args["reset"]); len(v) > 0 {
		out = append(out, w(locales.RpaFieldReset()), rpaValue(rpaResetName(strings.Join(v, ","))))
	}
	if len(out) == 0 {
		out = append(out, rpaValue(""))
	}
	return out
}

// rpaLatLng reads a location arg, as YAML or the editor left it.
func rpaLatLng(v any) (lat, lng float64, ok bool) {
	m, _ := v.(map[string]any)
	lat, ok1 := rpaFloat(m["latitude"])
	lng, ok2 := rpaFloat(m["longitude"])
	return lat, lng, ok1 && ok2
}

// rpaParseLatLng reads "latitude, longitude", with either comma.
func rpaParseLatLng(v string) (lat, lng float64, ok bool) {
	a, b, found := strings.Cut(strings.ReplaceAll(v, "，", ","), ",")
	if !found {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	lng, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	ok = err1 == nil && err2 == nil && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180
	return lat, lng, ok
}

func rpaFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	}
	return 0, false
}

// rpaStrings reads a list arg, as YAML or the editor left it.
func rpaStrings(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		var out []string
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func rpaRotationName(v string) string {
	switch v {
	case "":
		return locales.RpaDeviceKeep()
	case "portrait":
		return locales.GwValuePortrait()
	case "landscape":
		return locales.GwValueLandscape()
	case "upside_down":
		return locales.GwValueUpsideDown()
	case "reverse_landscape":
		return locales.GwValueReverseLandscape()
	case "auto":
		return locales.GwValueAutoRotate()
	}
	return v
}

func rpaAppearanceName(v string) string {
	switch v {
	case "light":
		return locales.GwValueLight()
	case "dark":
		return locales.GwValueDark()
	}
	return v
}

// rpaFoldName is a fold as a choice says it.
func rpaFoldName(v string) string {
	switch v {
	case "closed":
		return locales.GwValueFoldClosed()
	case "half":
		return locales.GwValueFoldHalf()
	case "open":
		return locales.GwValueFoldOpen()
	}
	return v
}

// rpaResetName is what a device action puts back, its names joined by
// commas, as one choice says it.
func rpaResetName(v string) string {
	if v == "" {
		return locales.RpaDeviceNoReset()
	}
	names := strings.Split(v, ",")
	for i, n := range names {
		switch n {
		case "all":
			names[i] = locales.RpaDeviceResetAll()
		case "rotation":
			names[i] = locales.GwSwitchRotation()
		case "appearance":
			names[i] = locales.GwSwitchAppearance()
		case "location":
			names[i] = locales.GwSwitchLocation()
		case "fold":
			names[i] = locales.GwSwitchFold()
		case "language":
			names[i] = locales.RpaDeviceLanguage()
		}
	}
	return strings.Join(names, locales.ListSeparator())
}
