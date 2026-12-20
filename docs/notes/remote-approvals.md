# Answering approvals away from the computer

People step away from the computer while an agent works, and a held step (a payment, a send, a deletion) then times out as Deny after 60 s. [DESIGN.md](../DESIGN.md) lists "Approve from a notification, a phone push or a chat app" for M4. The first way in is the web console ([web-console.md](web-console.md)): its Needs you panel answers approvals from a browser on the person's phone or another computer, through Tailscale.

Status: decided 2026-12-17/18, built with the web console (answering in W2). The earlier approvals page, with a passkey per phone, is gone.

## What holds

1. **The person sees what the desktop card shows**: the screenshot with the target, the title and detail, the rule that asked, the app, the phone, the agent, the time left.
2. **No Tailscale Funnel**, nothing on the public internet. The console listens on this computer's tailnet addresses only.
3. **Timeouts unchanged.** The deadline is the gateway's; no answer, or a later one, means Deny.
4. **Two places answering**: the first answer wins (`approval.ErrNotOpen` for the other); the other side's card goes away.

## Who can answer

A device may use the console, approvals included, when its connection comes from a tailnet address of a device signed in to Tailscale as the person this computer is signed in as, and not tagged (`internal/webconsole/identity.go`). This computer itself, tagged devices, other people's devices and unknown addresses are refused, and so is an address on another network this computer is on (a local network that uses Tailscale's 100.64.0.0/10 too, where any device could take it). Headers such as `Tailscale-User-Login` mean nothing; a change must also come from the console's own page (`Origin`, JSON only).

There is no passkey, password or token: being one of the person's devices is the proof.

## What this gives up

- **An agent can approve its own step from the web console** (accepted 2026-12-17, extended to this computer 2026-12-20). Any program on this computer or on any of the person's other devices on the tailnet can call the console, approvals and payments included: Claude Code here or on the person's laptop, a script, a browser extension. With **Devices on the local network too** on, so can any device on that network. The old page's rule, "no agent approves itself", no longer holds for the web.
- **The busy rule covers only some phones.** A write from a phone that an agent's task drives, or drove in the last 30 s (`DeviceView.LeaseGen`, `LeaseEnded`), is refused (from W1), so an agent driving the phone on which the console is open cannot tap Allow there. This works only for phones whose address Automan knows: on the tailnet, Android phones with Away from home on; on the local network, Android phones it reaches over Wi-Fi.
- Someone holding the person's unlocked phone with the console open can answer.

On this computer the console answers anyone at http://localhost:7466; the panel in Automan's window is answered as before.

## What only the computer answers

The console lists these as "Answer this on the computer":

- an agent's first connection (it needs a scope the person picks),
- opening a blocked app (`Unblock`),
- phone setup, rule changes and the default permission mode.

## Later

- **A push that wakes the phone.** The console answers only while it is open. Web Push (an installed web app on iOS 16.4+, Chrome on Android) would carry a content-free "Automan needs you"; the card and the answer stay on the tailnet.
- Desktop notifications with Allow / Deny once MyGo has notification actions.
