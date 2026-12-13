package ui

import (
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/internal/screen"
)

// fakeCheckout draws a food app's checkout page as a phone's screenshot
// shows it: w × h points at scale pixels a point, in Chinese when zh is
// set, two columns when it is wider than tall. It returns the picture and
// the Place order button's bounds in its pixels, for the approval card's
// tests and pictures: nothing here comes from a real phone.
func fakeCheckout(t *testing.T, w, h int, scale float32, zh bool) (image.Image, screen.Rect) {
	t.Helper()
	words := map[string]string{
		"back": "Cart", "title": "Checkout", "shop": "Golden Wok", "eta": "Delivery · 20–30 min",
		"order": "YOUR ORDER", "item": "Chicken rice bowl", "note": "No cilantro", "price": "$11.50",
		"sub": "Subtotal", "fee": "Delivery", "feeP": "$1.30", "total": "Total", "totalP": "$12.80",
		"pay": "PAY WITH", "card": "Visa •••• 4242", "to": "DELIVER TO", "addr": "88 Market St, Apt 5",
		"button": "Place order · $12.80",
	}
	if zh {
		words = map[string]string{
			"back": "购物车", "title": "确认订单", "shop": "金碗小厨", "eta": "配送 · 20–30 分钟",
			"order": "你的订单", "item": "鸡肉饭", "note": "不要香菜", "price": "¥11.50",
			"sub": "小计", "fee": "配送费", "feeP": "¥1.30", "total": "合计", "totalP": "¥12.80",
			"pay": "支付方式", "card": "招商银行储蓄卡 (4242)", "to": "送至", "addr": "人民路 88 号 5 单元",
			"button": "提交订单 · ¥12.80",
		}
	}
	orange, ink, ink2, line, white := s.Hex("#ff6a13"), s.Hex("#1c1c1e"), s.Hex("#8a8a8e"), s.Hex("#e6e6ea"), s.Hex("#ffffff")
	text := func(t string, size float32, weight s.Weight, col s.Color) mg.Element {
		return mg.Text(t).Style(s.FontSize(size), s.FontWeight(weight), s.TextColor(col))
	}
	section := func(title string, body func()) {
		mg.Column().Style(s.Gap(8)).Children(func() {
			text(title, 13, 600, ink2)
			mg.Column().Style(s.Padding(14, 16), s.Radius(14), s.Background(white), s.Gap(10)).Children(body)
		})
	}
	row := func(left, right string, bold bool) {
		weight := s.Weight(400)
		if bold {
			weight = 700
		}
		mg.Row().Style(s.Align(s.Center)).Children(func() {
			text(left, 16, weight, ink)
			mg.Spacer()
			text(right, 16, weight, ink)
		})
	}
	order := func() {
		mg.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(14, 16), s.Radius(14), s.Background(white)).Children(func() {
			mg.Box().Style(s.Size(48), s.Radius(12), s.Background(orange), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				text(string([]rune(words["shop"])[:1]), 22, 800, white)
			})
			mg.Column().Style(s.Gap(2)).Children(func() {
				text(words["shop"], 17, 650, ink)
				text(words["eta"], 14, 400, ink2)
			})
		})
		section(words["order"], func() {
			mg.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
				text("1×", 16, 600, orange)
				mg.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					text(words["item"], 16, 400, ink)
					text(words["note"], 14, 400, ink2)
				})
				text(words["price"], 16, 400, ink)
			})
			mg.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(line))
			row(words["sub"], words["price"], false)
			row(words["fee"], words["feeP"], false)
			row(words["total"], words["totalP"], true)
		})
	}
	pay := func() {
		section(words["pay"], func() {
			mg.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				mg.Box().Style(s.Width(34), s.Height(22), s.Radius(4), s.Background(s.Hex("#1a1f71")))
				text(words["card"], 16, 400, ink).Style(s.Grow(1))
				mg.Icon(icChevR).Style(s.FontSize(16), s.TextColor(ink2))
			})
		})
		section(words["to"], func() {
			mg.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				text(words["addr"], 16, 400, ink).Style(s.Grow(1))
				mg.Icon(icChevR).Style(s.FontSize(16), s.TextColor(ink2))
			})
		})
	}
	place := func() {
		mg.Box().Style(s.Height(54), s.Width(s.Fill), s.Radius(27), s.Background(orange), s.Align(s.Center), s.Justify(s.Center)).
			Label("place-order").Children(func() {
			text(words["button"], 17, 650, white)
		})
	}
	view := func() {
		wide := w > h
		mg.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#f2f2f7"))).Children(func() {
			// The status bar, the navigation bar.
			mg.Row().Style(s.Height(48), s.Padding(0, 28), s.Align(s.Center)).Children(func() {
				text("9:41", 16, 650, ink)
				mg.Spacer()
				mg.Box().Style(s.Width(26), s.Height(12), s.Radius(3.5), s.BorderWidth(1), s.BorderColor(ink2), s.Padding(2)).Children(func() {
					mg.Box().Style(s.Width(17), s.Height(6), s.Radius(1.5), s.Background(ink))
				})
			})
			mg.Row().Style(s.Height(44), s.Padding(0, 12), s.Align(s.Center)).Children(func() {
				mg.Row().Style(s.Gap(2), s.Align(s.Center), s.Width(110)).Children(func() {
					mg.Icon(icChevL).Style(s.FontSize(22), s.TextColor(orange))
					text(words["back"], 17, 400, orange)
				})
				text(words["title"], 17, 650, ink).Style(s.Grow(1), s.TextAlign(s.Center))
				mg.Box().Style(s.Width(110))
			})
			if wide {
				mg.Row().Style(s.Grow(1), s.Padding(8, 28, 24, 28), s.Gap(24), s.Align(s.Start)).Children(func() {
					mg.Column().Style(s.Grow(1), s.Basis(0), s.Gap(18)).Children(order)
					mg.Column().Style(s.Grow(1), s.Basis(0), s.Gap(18)).Children(func() {
						pay()
						place()
					})
				})
				return
			}
			mg.Column().Style(s.Grow(1), s.Padding(8, 18, 0, 18), s.Gap(18)).Children(func() {
				order()
				pay()
			})
			mg.Column().Style(s.Padding(12, 18, 34, 18), s.Background(white), s.BorderWidth(1, 0, 0, 0), s.BorderColor(line)).Children(place)
		})
	}
	tt := mg.NewTester(view, float32(w), float32(h))
	defer tt.Close()
	tt.SetScale(scale)
	tt.Frame()
	r, ok := tt.Find("place-order")
	if !ok {
		t.Fatal("no Place order button on the fake checkout")
	}
	return tt.Image(), screen.Rect{X: int(r.X * scale), Y: int(r.Y * scale), W: int(r.W * scale), H: int(r.H * scale)}
}
