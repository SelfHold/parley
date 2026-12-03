# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Before 1.0.0 the vault and cache formats and the gRPC API may change between minor versions.

## [Unreleased]

### Added

- **macOS app.** `make build-mac` builds `Parley.app` (Apple silicon and Intel) with the core
  inside; `make package-mac` makes a disk image.

## [0.3.1] - 2026-12-02

### Added

- **Read marks in the chat list**: your last message in a chat shows one check (sent) or two
  (read by the other side), as in the chat itself. Not in forums and Saved Messages.

### Changed

- Opening a chat from the search results clears the search, so the full chat list is back.

### Fixed

- **Linux: the window after a monitor change.** When the monitor configuration changed
  (a monitor plugged in or out, the lid closed, another resolution or scale), the window
  became huge and cut off (X11) or drew into a quarter of itself (Wayland). The window now
  follows the new scale; it may blink once while it does.
- **Telegram reactions**: adding or taking back a reaction could fail with "the reaction was
  sent, but the server did not return the result" although it was sent. When Telegram's
  answer does not carry the new reactions, Parley now asks for them.

## [0.3.0] - 2026-12-02

### Changed

- No changes for users: 0.2.0 rebuilt under the new version number.

## [0.2.0] - 2026-12-02

### Added

- **Telegram links open in the app**: `tg://` and `t.me` links, tapped in a message or opened
  from the system, open the chat, or show the chat with its description and members and ask
  before joining (also by invite and by join request to the admins). With several Telegram
  accounts the chat opens in the one that has it, or Parley asks which account joins. A link
  no account owns goes to the browser. Linux: Parley registers as the `tg://` handler when no
  other app is; Android: `t.me` links are offered after "Open supported links" in the app's
  settings.
- **Read marks on your own messages** (Telegram, VK Teams, VK): one check when sent, two when
  the other side (in a group: somebody) has read it. Forum topics have their own.
- **Last seen** in direct chats, profiles and member lists ("last seen yesterday at 14:05").
  Telegram's hidden times are shown as it rounds them (recently, within a week, within a
  month); Slack's only while Parley runs. Opening a direct chat refreshes the presence.
- **Who read it and who reacted**: from a message's menu, or by holding (right-clicking) a
  reaction. Telegram names readers with read times in direct chats and small groups and
  shows a channel post's views; Slack, VK Teams and VK name who reacted.
- **Deleting other people's messages**: only for yourself where the messenger allows it, and
  for everyone in Telegram direct chats and where you are an admin. Several selected messages
  can be deleted at once from the selection bar; the dialog says how many of them can be.
- **HTML mail with its layout**: tables, styles and the pictures embedded in the message are
  shown, on a white page, after the core rebuilds the HTML from an allowlist; scripts are
  dropped and remote content is still never loaded. Embedded pictures are no longer listed as
  attachments. A plain-text mail is read as Markdown.

### Changed

- **Linux: one Parley per user.** Starting the app again, or opening a `tg://` link, shows
  the window that is already running.
- Mentions with "@" also work in direct chats.
- Long lines in code blocks wrap instead of scrolling sideways.

### Fixed

- **Slack**: an e-mail address (or phone) in a message is no longer shown twice, as
  "a@example.com (a@example.com)".

## [0.1.0] - 2026-11-29

First version (not published as a release).

### Added

- **Messengers**: Telegram (QR code or phone sign-in, cloud password), Slack (browser session
  or OAuth app), VK Teams (login/password or web session, on-premises servers) and VK (QR
  code). Any number of accounts per messenger; all chats in one list, each knowing its
  account.
- **Chats**: unread counters, history cached and gap-filled, sending and replying, read
  marks, typing, Markdown in the composer, optional link previews, audio, voice and video
  played in the app. Where the messenger supports it: editing and deleting own messages,
  files and pictures (Telegram albums), reactions, forwarding, threads and channel comments,
  Telegram forum topics, "@" mentions, chat info with members, chat folders, mute, pin,
  archive and leave, online presence.
- **Calls**: 1:1 Telegram audio and video calls (WebRTC, end-to-end encrypted).
- **Mail and calendars**: Google (Gmail and Google Calendar, OAuth in the browser),
  Mail.ru / VK WorkSpace and any IMAP/SMTP/CalDAV servers. All inboxes merged into one list
  with bulk mark, move and delete across accounts; all calendars in one month view, with
  repeating events edited as this occurrence, this and following, or the whole series.
  Nothing of the mail is cached on disk.
- **Vault** (`vault.parley`, Argon2id + XChaCha20-Poly1305) with every account's
  credentials, an encrypted cache, "remember on this machine" through the system keychain
  on desktop and fingerprint unlock on Android. Credentials never leave the core.
- **Sync through Shard** (optional): the vault is kept in your Shard vault, so all devices
  get the same accounts; copies from different devices are merged.
- **Apps**: Linux desktop (core linked into the app, tray icon, notifications; deb, rpm and
  Arch packages) and Android (foreground service with notifications). English and Russian
  UI. A Demo messenger (`make run-demo`) and a debug CLI `parley`.

[Unreleased]: https://github.com/SelfHold/parley/compare/v0.3.1...HEAD
[0.3.1]: https://github.com/SelfHold/parley/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/SelfHold/parley/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/SelfHold/parley/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/SelfHold/parley/releases/tag/v0.1.0
