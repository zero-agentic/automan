package policy

import (
	"testing"

	"github.com/zero-agentic/automan/internal/screen"
)

var (
	xiaomei = screen.App{Name: "小美", ID: "com.meituan.android.beam"}
	wechat  = screen.App{Name: "WeChat", ID: "com.tencent.mm"}
	mybank  = screen.App{Name: "Example Bank", ID: "com.example.mybank"}
)

// composer is a chat's text field at the bottom of the screen, holding
// text, with the send button (sendButton) on its row.
func composer(text string) screen.Element {
	return screen.Element{Role: screen.RoleInput, Label: text, Content: text, States: []string{screen.StateEditable},
		Bounds: screen.Rect{X: 40, Y: 2200, W: 800, H: 120}}
}

// hinted is a field that holds text, with the hint its text stands in
// place of.
func hinted(e screen.Element, hint string) screen.Element {
	e.Hint = hint
	return e
}

func sendButton(label string) screen.Element {
	return screen.Element{Ref: 1, Role: screen.RoleButton, Label: label, Bounds: screen.Rect{X: 860, Y: 2210, W: 180, H: 100}}
}

func text(label string, y int) screen.Element {
	return screen.Element{Role: screen.RoleText, Label: label, Bounds: screen.Rect{X: 40, Y: y, W: 900, H: 60}}
}

// TestChatSendIsNoPayment: a chat's send button beside its composer is a
// commit, not a payment, when only the chat's history shows prices
// (GitHub issue #132: "Pay: “发送”?" in Meituan's 小美). The person's rules
// for sending messages, or for commits outside chat apps, still apply.
func TestChatSendIsNoPayment(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		rule string
	}{
		{"小美", tapOn(xiaomei, sendButton("发送"), text("麻辣香锅 ¥39.9 起", 600), text("人均 ¥65 · 距你 1.2km", 700),
			composer("附近有什么不辣的川菜？")), "Commits"},
		{"WeChat, prices in the history", tapOn(wechat, sendButton("发送"), text("这副耳机 ¥299 值吗", 900),
			text("Black Friday: $49.99", 1000), composer("挺好的")), "Messages"},
		{"WeChat in English", tapOn(wechat, sendButton("Send"), text("It was $12 at the market", 900), composer("Nice")), "Messages"},
		{"a search box at the top", tapOn(wechat, sendButton("Send"), text("$12", 900), composer("ok"),
			screen.Element{Role: screen.RoleInput, Label: "Search", States: []string{screen.StateEditable},
				Bounds: screen.Rect{X: 40, Y: 100, W: 1000, H: 100}}), "Messages"},
		// A channel's name with a search word in it leaves its compose
		// field the composer.
		{"Slack, a channel that names search", tapOn(slack, sendButton("Send"), text("Pays $120k, remote", 900),
			hinted(composer("Applied!"), "Message #find-a-job")), "Messages"},
	}
	for _, c := range cases {
		v := Default().Evaluate(c.in)
		if v.Decision != Allow || !v.Has(Commit) || v.Has(Payment) {
			t.Errorf("%s by default: %v %q (kinds %v), want a commit that is no payment", c.name, v.Decision, v.Rule, v.Kinds)
		}
		if v := commitsEngine(t).Evaluate(c.in); v.Decision != Ask || v.Rule != c.rule || v.Has(Payment) {
			t.Errorf("%s with the templates: %v %q (kinds %v), want %q", c.name, v.Decision, v.Rule, v.Kinds, c.rule)
		}
	}
}

// TestSendStaysPayment: a send button stays a payment whenever it may move
// money: an amount in its label or in a text field, an amount on a screen
// without a composer beside it, a label that names money, a finance app.
func TestSendStaysPayment(t *testing.T) {
	history := text("麻辣香锅 ¥39.9 起", 600)
	amountField := func(content string, y int) screen.Element {
		return screen.Element{Role: screen.RoleInput, Label: "Amount, " + content, Content: content,
			States: []string{screen.StateEditable}, Bounds: screen.Rect{X: 40, Y: y, W: 1000, H: 120}}
	}
	address := screen.Element{Role: screen.RoleInput, Label: "Recipient, 0x3f5C…9a21", Content: "0x3f5C…9a21",
		States: []string{screen.StateEditable}, Bounds: screen.Rect{X: 40, Y: 400, W: 1000, H: 120}}
	wide := screen.Element{Ref: 1, Role: screen.RoleButton, Label: "Send", Bounds: screen.Rect{X: 40, Y: 2200, W: 1000, H: 120}}
	cases := []struct {
		name string
		in   Input
	}{
		{"wallet: the amount typed into a field", tapOn(dex, wide, address, amountField("0.5 ETH", 700), text("≈ $1,500", 850))},
		{"wallet: a number alone in a field on the button's row", tapOn(dex, sendButton("Send"),
			text("Balance 2.1 ETH", 1800), screen.Element{Role: screen.RoleInput, Label: "0.5", Content: "0.5",
				States: []string{screen.StateEditable}, Bounds: screen.Rect{X: 40, Y: 2200, W: 800, H: 120}})},
		{"wallet: confirmation page without a field", tapOn(dex, wide, text("0.5 ETH ≈ $1,500", 600),
			text("To 0x3f5C…9a21", 800), text("Network fee 0.0004 ETH", 900))},
		{"chat: the composer holds an amount", tapOn(wechat, sendButton("发送"), composer("转你 ¥200"))},
		{"chat: the amount in the label", tapOn(wechat, sendButton("Send $20"), history, composer("for lunch"))},
		{"chat: the label names money", tapOn(wechat, sendButton("Send money"), history, composer("lunch"))},
		{"chat: a red packet", tapOn(wechat, sendButton("发送红包"), history, composer("恭喜发财"))},
		{"chat: two fields", tapOn(wechat, sendButton("发送"), history, composer("hi"), amountField("", 1500))},
		{"chat: the field far from the button", tapOn(wechat, sendButton("发送"), history, screen.Element{
			Role: screen.RoleInput, Label: "Note", States: []string{screen.StateEditable}, Bounds: screen.Rect{X: 40, Y: 900, W: 1000, H: 120}})},
		{"chat: no bounds", Input{Op: OpTap, App: wechat, Target: &screen.Element{Ref: 1, Role: screen.RoleButton, Label: "发送"},
			Screen: &screen.Screen{App: wechat, Elements: []screen.Element{history, composer("hi")}}}},
	}
	for _, c := range cases {
		if v := Default().Evaluate(c.in); v.Decision != Ask || v.Rule != "Payments" || !v.Has(Payment) {
			t.Errorf("%s: %v %q (kinds %v), want a payment", c.name, v.Decision, v.Rule, v.Kinds)
		}
	}

	// A finance app's chat, which the person allowed for the task, may
	// move money whatever its send button says.
	in := tapOn(mybank, sendButton("发送"), text("本月账单 ¥1,234.00", 600), composer("能分期吗"))
	in.AllowBlocked = true
	if v := Default().Evaluate(in); v.Decision != Ask || v.Rule != "Payments" || !v.Has(Payment) {
		t.Errorf("finance app chat: %v %q (kinds %v), want a payment", v.Decision, v.Rule, v.Kinds)
	}
}

func TestSendLabels(t *testing.T) {
	for _, l := range []string{"Send", "send", "发送", "發送", "傳送", "送信", "보내기", "전송", "Enviar", "Senden", "Отправить"} {
		if !isSendLabel(l) {
			t.Errorf("%q is no send label", l)
		}
	}
	for _, l := range []string{"Send money", "Send $20", "发送红包", "转账", "Send gift", "Pay", "确认发送", "Senden 5 €", ""} {
		if isSendLabel(l) {
			t.Errorf("%q is a send label", l)
		}
	}
}

// TestTapSendAsksAsMessage: tapping a chat's send button sends a message,
// as Enter does, so the Messages rule alone asks before it, in every
// language and by an icon's id. Other taps in a chat, and send buttons
// outside chats, do not send a message.
func TestTapSendAsksAsMessage(t *testing.T) {
	messages := screen.App{Name: "Messages", ID: "com.google.android.apps.messaging"}
	telegram := screen.App{Name: "Telegram", ID: "org.telegram.messenger"}
	line := screen.App{Name: "LINE", ID: "jp.naver.line.android"}
	kakao := screen.App{Name: "KakaoTalk", ID: "com.kakao.talk"}
	instagram := screen.App{Name: "Instagram", ID: "com.instagram.android"}
	imessage := screen.App{Name: "Messages", ID: "com.apple.MobileSMS"}
	icon := func(id string) screen.Element {
		e := sendButton("")
		e.ID = id
		return e
	}
	text := func(label string) screen.Element {
		return screen.Element{Ref: 1, Role: screen.RoleText, Label: label, Bounds: screen.Rect{X: 600, Y: 1800, W: 200, H: 40}}
	}
	e := Default()
	e.file.Rules = append([]Rule{ask("Messages", string(SendMessage))}, e.file.Rules...)
	sends := []struct {
		name string
		in   Input
	}{
		{"Google Messages, SMS", tapOn(messages, sendButton("Send SMS"), composer("On my way"))},
		{"Google Messages, RCS", tapOn(messages, sendButton("Send end-to-end encrypted message"), composer("On my way"))},
		{"Google Messages in German", tapOn(messages, sendButton("SMS senden"), composer("Bin unterwegs"))},
		{"Google Messages in Japanese", tapOn(messages, sendButton("SMS を送信"), composer("今向かってます"))},
		{"Google Messages in Korean", tapOn(messages, sendButton("메시지 보내기"), composer("가는 중"))},
		{"Google Messages in Chinese", tapOn(messages, sendButton("发送短信"), composer("马上到"))},
		{"WhatsApp", tapOn(whatsapp, sendButton("Send"), composer("hi"))},
		{"WhatsApp in Spanish", tapOn(whatsapp, sendButton("Enviar"), composer("hola"))},
		{"WhatsApp in French", tapOn(whatsapp, sendButton("Envoyer"), composer("salut"))},
		{"WhatsApp in Italian", tapOn(whatsapp, sendButton("Invia"), composer("ciao"))},
		{"WhatsApp by its icon", tapOn(whatsapp, icon("com.whatsapp:id/send"), composer("hi"))},
		{"Telegram in Russian", tapOn(telegram, sendButton("Отправить"), composer("привет"))},
		{"WeChat", tapOn(wechat, sendButton("发送"), composer("好的"))},
		{"LINE in Japanese", tapOn(line, sendButton("送信"), composer("了解"))},
		{"LINE in Traditional Chinese", tapOn(line, sendButton("傳送"), composer("好"))},
		{"KakaoTalk", tapOn(kakao, sendButton("전송"), composer("네"))},
		{"iMessage by its id", tapOn(imessage, icon("sendButton"), composer("ok"))},
		{"Instagram, a direct message", tapOn(instagram, sendButton("Send"), composer("lol"))},
		{"Slack, a paper plane", tapOn(slack, icon("paperplane.fill"), hinted(composer("Applied!"), "Message #find-a-job"))},
	}
	for _, c := range sends {
		if v := e.Evaluate(c.in); v.Decision != Ask || v.Rule != "Messages" || !v.Has(SendMessage) {
			t.Errorf("%s: %v %q (kinds %v), want the Messages rule", c.name, v.Decision, v.Rule, v.Kinds)
		}
	}
	others := []struct {
		name string
		in   Input
	}{
		{"a chat in the list", tapOn(whatsapp, screen.Element{Ref: 1, Role: screen.RoleButton, Label: "Sam, Send me the photos",
			Bounds: screen.Rect{X: 0, Y: 400, W: 1080, H: 160}})},
		{"attach", tapOn(whatsapp, sendButton("Attach"), composer("hi"))},
		{"a sent message's status", tapOn(messages, text("Sent"), composer(""))},
		{"已发送", tapOn(wechat, text("已发送"), composer(""))},
		{"a setting that names sending", tapOn(telegram, screen.Element{Ref: 1, Role: screen.RoleSwitch, Label: "Send link previews",
			Bounds: screen.Rect{X: 40, Y: 600, W: 1000, H: 120}})},
		{"a send status icon", tapOn(whatsapp, icon("com.whatsapp:id/send_status"))},
		{"a send button outside chats", tapOn(dinely, sendButton("Send"), composer("Table for two at 8"))},
		{"search", tapOn(whatsapp, sendButton("Search"))},
	}
	for _, c := range others {
		if v := e.Evaluate(c.in); v.Decision != Allow || v.Has(SendMessage) {
			t.Errorf("%s: %v %q (kinds %v), want no message", c.name, v.Decision, v.Rule, v.Kinds)
		}
	}
}
