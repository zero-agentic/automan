# Changelog

What changed for people in each release of Automan, newest first. Versions are semver, MAJOR.MINOR.PATCH, starting at 0.0.1. Notes wait under "Unreleased" until the next release takes them; see [docs/RELEASING.md](docs/RELEASING.md).

## Unreleased

- When a VPN on the iPhone holds back its live video (Include All Networks on, as in Shadowrocket), Automan shows screenshots instead of no picture, and taps and typing still work. The live video comes back by itself once the option is off; Try the live video again in the phone's header tries at once.
- On a Mac with the iPhone on a cable, Show over USB shows such an iPhone live through USB screen capture, as QuickTime Player does. Choose between USB screen capture and screenshots in the phone's header.
- Settings › Providers lists the model providers, each with its logo: add a provider's API key, turn its models on or off, fetch its model list, set a model's price, and add any service that speaks the OpenAI or Anthropic API.
- Ask Automan and your agent definitions pick their model from the models you turned on. Your earlier model settings are not carried over: choose the model again in Settings › Agents; saved API keys still work.
- Paste dataset has Smart parse: the model of Ask Automan works out the columns of loosely formatted lines from the first 10 of them, and Automan reads every line with those columns on your computer. Restore puts back what you pasted.
- A task Automan was doing when it closed or crashed now shows as Interrupted, in Ask Automan and in Activity, and you can continue it.
- Continuing a task that ended at its time limit while Automan was about to act no longer fails.
- Pinky is now Automan, with a new name and a new icon. Automan starts over at version 0.0.1 and does not update an installed Pinky: install Automan, and Automan for Android, anew.
- Settings › Agents has Connected, Definitions and Skills tabs.
- Skills: import a skill folder and read it in full before keeping it, write or edit your own, and switch each one on or off. Ask Automan reads a skill when a task needs it, and a skill about an app when a task opens that app; write /skill:name in a task to use one.
- Agent definitions: write your own agent for Ask Automan with its own instructions, tools, model, limits and skills, and choose it in Settings › Agents › Ask Automan.
- Tasks and Datasets are new in the sidebar: run the same steps on several phones for each row of a table, with Queue or Round robin, retries, Pause, Resume, Stop and exports.
- Datasets can be imported, pasted or edited in the app. Secret columns are sealed on this computer, shown only after you confirm, and never shown to the AI or kept in history, transcripts or exports.
- A batch task that types secrets, installs an app or clears its data asks once, with Authorize and start; Settings › Safety lists the active authorizations, each with Revoke.
- New task takes a goal in your words: Automan splits it across your phones and reports back. A batch it proposes waits for your OK.
- Agents can clear an app's data with phone_app; Automan asks you every time.
- Settings › Advanced › Network proxy chooses how Automan reaches the internet: the system's proxy (the default), no proxy, or your own HTTP or SOCKS5 proxy, entered as its host and port, with a user name and password if it needs them. It is saved as you type.
- The chosen option of a segmented choice, such as the tabs of Settings › Agents or a proxy's protocol, now stands out clearly.
- When an iPhone says its screen is upright while the app in front is in landscape, Automan now reads the screen the way the app shows it, so elements are where they appear. Taps and swipes are refused with the reason instead of landing in the wrong place, and work again once the iPhone is held upright.
- Automan's log now records what an iPhone says about its screen when that disagrees with the app in front, and when Automan can't read it, so a report sent with Help › Send Feedback… shows why.
- On some Android phones, the Xiaomi Mi 10 Pro among them, screenshots, the live picture and recordings now show the phone's own colors; vivid colors used to look off.
- Screenshots Automan takes from a phone's video, when an Android phone works in the background or an iPhone is connected over Wi-Fi, are no longer slightly darker than the phone's own.
- PNG screenshots Automan saves are now marked as sRGB, as the phone's own screenshots are.
- On Windows, deleting a batch task with a goal right as it ends now also deletes its conversation.
- In a narrow window, Import… and New skill in Settings › Agents › Skills move to a line of their own instead of running past the edge.
- `automan helper` now exits with status 2 instead of 1 when its command line is wrong, as Automan's other commands do, and reports a flag it doesn't take once instead of twice.
- Settings are easier to read: descriptions are shorter and say only what each setting does.
- Edit rules file opens the rules in Automan, with highlighting, and saves only rules Automan can use.
- The panel beside a phone is now a chat thread: your messages, agents' messages, each run with its steps, and Automan's replies, with one box to start, steer or continue a conversation.
- A conversation you continue stays one task in Activity, also after Automan restarts, with a screen recording for each time it ran.
- A phone's conversations list every conversation and task on it, including ones that ended before they reached the phone.
- Messages you send Automan while it works can be edited or withdrawn until it reads them, and are kept if Automan closes.
- When a conversation can't be opened, the thread says so and offers Try again.
- An agent can no longer add messages to a conversation you continued yourself unless you allow that agent to use your phones.
- The box under a phone's conversation has a toolbar: add pictures or the current screen, choose which of your skills the conversation may use (before it starts or while it runs; built-in skills are always on), choose the model and see a task's limits and today's use, all from one row.
- Every message in a conversation can carry pictures and ask about the current screen, not only the first one.
- Switch the model in the middle of a conversation, also to another provider's, from the model menu under it: Automan uses it from its next step, and the thread shows where you switched. A model that cannot read the conversation is refused at once.
- Choose how much the model thinks (Off, Low, Medium, High, and Extra high or Max where the model has them) beside the model in the box, each level with what it does; new conversations use the level you chose last, Medium at first.
- The model menu shows whether each model reads pictures and reasons, how much it can read at once, and its prices.
- A conversation shows how much of its model's context it fills, with the details when you point at it or click it.
- Copy under Automan's reply turns into a check for a moment once it has copied.
- While a task runs you see Automan's words and thinking as the model writes them, and each step keeps the model's thinking folded under it, also after Automan restarts.
- Long tasks no longer stop when they fill the model's context: Automan summarizes the earlier steps, keeping what was done on the phone and your own words, and carries on. The thread shows while it summarizes, and keeps a line with the tokens summarized and what the summary cost.
- An answer that breaks off midway is asked for again.
- Claude's step notes now show a summary of its thinking.
- Settings › Providers takes cache read and cache write prices for a model, and, for a model you added by hand, whether it thinks before answering and at which levels, whether it reads pictures, its context window and its longest answer.
- Kimi models now show their cost in dollars, so the cost limit and usage work for them.
- GPT-6.2 Astra, GLM-5.4 and Qwen 4 Max are recognised when you type them.
- On the phone, Settings has a Reasoning level next to the model.
- On the phone, the task screen shows the task's model and reasoning level while it runs and after it ends; tap them to switch to another model or level, also another service's. The task keeps the address it was using.
- On the phone, the task screen shows how full the model's context is, and where Automan summarized earlier steps to make room, in Activity too.
- On the phone, the task screen shows Automan's answer as it is written, with its thinking folded above it.
- On an Android phone, every message to a task can carry pictures and ask about the current screen: when you start it, while it runs and when you continue it.
- On the iPhone, every message to a task can carry pictures, also while it runs and when you continue it.
