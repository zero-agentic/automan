# Changelog

What changed for people in each release of Automan, newest first. Versions are semver, MAJOR.MINOR.PATCH, starting at 0.0.1. Notes wait under "Unreleased" until the next release takes them; see [docs/RELEASING.md](docs/RELEASING.md).

## Unreleased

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
