# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Before 1.0.0 the vault and cache formats and the gRPC API may change between minor versions.

## [Unreleased]

## [0.8.0] - 2026-12-25

### Changed

- Chat folders of several accounts with the same name show as one option over the chat list,
  with the chats of all of them, instead of one per account.
- The scrolling row of folder chips over the chat list is now one select: it opens a list with a
  search field where any number of folders and the archive can be ticked; the chat list shows
  the chats of all of them.

### Fixed

- Forwarding to VK from another messenger: a video goes as a VK video (as a document when VK
  refuses that), and a failed upload says what VK answered instead of `%!w(<nil>)`.
- Forwarding between messengers: when the other chat refuses a file, the message goes with the
  file by name instead of not at all; the notice says why.
- Slack: emoji names in the text (`:warning:`, `:large_yellow_circle:`, `:raised_hands::skin-tone-2:`)
  show as emoji, in apps' and bots' messages too; every standard Slack emoji is known now, with
  skin tones, not only the most common ones.
- The photo viewer and the video player no longer underline their text (the file size, the
  counter, errors) with a double yellow line.
- Tables: the actions column is as wide as the row with the most buttons, so a row with more
  than four no longer has its last buttons cut off.

## [0.7.1] - 2026-12-22

### Fixed

- The desktop header is as tall as in the other SelfHold apps again, so the window buttons
  line up with theirs (they sat 1 px higher).

## [0.7.0] - 2026-12-22

### Added

- **Discord**, as a new messenger. Add account → Discord → Browser session signs in your own
  account with the web client's token (on Android and macOS also on Discord's page inside
  Parley): direct messages, group DMs and the text and announcement channels of your servers,
  each server a chat folder, with unread counts and mutes from Discord. Bot signs in a bot of
  your own application: the servers it was invited to and the DMs people send it. Live events
  come over the gateway, which is resumed after a drop. Sending and replying, files (up to 10 per
  message), edits, deletes, reactions (custom emoji too), mentions, typing, presence in direct
  chats and read marks (browser session); Markdown goes to Discord as typed. Discord does not
  allow third-party clients on user accounts: see the caveat in the README.
- **Slack sign-in on Slack's own page**, on Android and macOS. Add account → Slack → Browser
  session has "Sign in on the page": Slack's sign-in opens inside Parley, and once the workspace
  is open the token and the `d` cookie are taken from it, with nothing to copy from the
  developer tools. The page starts signed out each time. On Linux the fields stay as before.
  Login steps can now offer such a page (`WebSignIn` in `LoginStepReply`).
- **Google with an app password**, no Google Cloud project needed. Add account → Google → App
  password takes the Gmail address and an app password (myaccount.google.com/apppasswords,
  needs 2-Step Verification). Mail goes over IMAP and SMTP (`imap.gmail.com`, `smtp.gmail.com`),
  the calendar over CalDAV and contacts over CardDAV. A calendar or address book Google does
  not serve to the account is left out, and mail still works. When the build has no built-in
  OAuth client this method comes first. CardDAV contacts are new for IMAP accounts.
- **Downloading media as in Telegram**, in every messenger (Telegram, Slack, VK Teams, VK). A file
  has a round button: an arrow downloads it, a ring fills with the progress and its cross
  cancels, and once the file is here the button turns into its icon and the row opens it at
  once. Videos get the same button over their preview, and pictures that are not loaded
  automatically get an arrow. The progress (with "1.2 MB / 5.0 MB") also shows while a file
  opens, saves, plays (voice and audio, where the play button turns into the ring), in the
  picture viewer and in the video player. Downloads are kept for the rest of the run. The
  Demo messenger has slow text files to try it out. New streaming RPC `MediaDownload`.
- **Upload progress** when sending files and pictures, in every messenger: under the files in
  the composer, "Uploading 2.1 MB of 6.8 MB · 31%" over a bar, then "Sending…" while the
  messenger makes the message. In the Demo messenger files take a moment to go up, to try it
  out. New streaming RPC `SendFiles`.

### Changed

- **Header buttons in fixed groups**: the screens, Settings and Lock, and the window buttons,
  with a separator between the groups.

### Fixed

- **Status bar**: the vault, the Shard sync status and the version sit at the right edge, as
  in Cellar, instead of in the middle of the bar.

## [0.6.0] - 2026-12-13

### Added

- **Contacts.** A new section shows the contacts of every Google and Telegram account, and on
  Android the phone book, as one list of people: entries that share a phone number or an
  e-mail address are one person, with every number and address and the places they are saved
  in. From a person: write in a messenger, write mail, call (Android). Search by name,
  organization, address or digits of a number. New RPCs `Contacts`, `SaveContact`,
  `CreateContact`, `DeleteContact`; `CAPABILITY_CONTACTS`, `CAPABILITY_EDIT_CONTACTS`,
  `KIND_CONTACTS`.
- **Contacts can be created, changed and deleted** in Google (People API), Telegram and the phone
  book. A new contact is saved where you tick, in one place or several at once; the editor says
  before saving what each place keeps (Telegram: names and one number, only for a number on
  Telegram) and names the places that failed.
- **Phone book sync on Android** (Settings, off by default): the phone book's contacts join
  the list, and the people only your accounts know are added to the phone book under a
  "Parley" account, so the dialer and other apps see them. Turning it off removes them.
- `parley contacts` in the CLI.

### Changed

- **Google asks for access to contacts.** Accounts added earlier must sign in again to show
  their contacts; until then Contacts says so for that account. Mail and calendars keep
  working. A self-built OAuth client needs the People API enabled.

## [0.5.0] - 2026-12-11

### Added

- **Replies lead to what they answer.** A click on the quote of a reply scrolls the chat to
  the original and highlights it, loading older messages as far as needed. A reply to a message
  older than what is loaded shows its sender and text instead of "an earlier message"
  (Telegram, Demo). New RPC `GetMessage`, `CAPABILITY_GET_MESSAGE`.
- **Forwards lead to their source.** A click on "Forwarded from …" opens the original: the
  channel post or the message it was saved from, or the chat with its author (Telegram, Demo).
  Message links (`t.me/name/123`, `t.me/c/…/123`, `tg://privatepost`) open their chat at
  that message. New `Message.forwarded_link`, `LinkTarget.message_id`.
- **A formatting bar in the composer.** The "text style" button next to the paper clip opens
  a bar for bold, italic, underline, strikethrough, spoiler, links, headings, numbered and
  bulleted lists, quotes, code and code blocks; a second click takes a style off. Ctrl+B, I, U,
  K, Shift+X and Shift+C do the same (Telegram, Slack, VK Teams, Demo). New
  `CAPABILITY_FORMAT`.
- **A menu for media.** A right click (or a hold) on a picture, video, voice message or file
  opens a menu for it, as in Telegram: open or play, open in another app, copy the image or file
  (Linux: it pastes into chats, editors and file managers), share (Android: the system's
  share sheet), save to Downloads, save as, and forward it alone; the message's own actions
  follow. In every messenger.
- **Forwards carry files to other messengers.** Forwarding to another account or messenger
  sends the pictures and files again as files where that chat takes files, instead of only
  their names (up to 100 MB per message).
- **Media in Telegram rich messages.** Photos, videos and files inside a rich message show as
  its attachments, with their captions in the text.
- **A person's profile from a group.** A click on a sender's name or avatar in a group, a
  thread or a topic opens their profile, with a "Message" button that opens the direct chat
  with them (Telegram, Slack, VK, VK Teams, Demo). New RPC `DirectChat`,
  `CAPABILITY_DIRECT`.

### Fixed

- **A right click on a file no longer saves it at once.** It saved the file to Downloads and
  opened the message menu at the same time; a hold on a file on a phone saved it too.
- **Telegram rich messages show their text.** Messages written with Telegram's rich layout
  (numbered and bulleted lists, checklists, headings, tables) showed up as an empty bubble.
  Their content is now shown with its formatting, lists indented.
- **Videos play smoothly on Linux.** The player could not get a GPU context on Flutter 3.50 and
  drew every frame on the CPU, so videos stuttered and showed at most 1080p. It renders on the
  GPU again, with VA-API decoding straight to the GPU. Patched copy of `media_kit_video` in
  `app/packages/`.

## [0.4.1] - 2026-12-09

### Fixed

- **The Linux window no longer freezes.** The app runs on Wayland now (XWayland was preferred
  before). On XWayland, GNOME at times stopped showing the window's new frames: the app worked
  and answered clicks, but the window kept its old picture until restart. `GDK_BACKEND=x11`
  brings XWayland back.

## [0.4.0] - 2026-12-08

### Added

- **Freeze reports (desktop).** When the window stops answering, `parley.log` and the Log
  screen say which part stood still (the UI thread or the drawing of frames), for how
  long, and what was open then: section, chat, dialog, window state and the core's events of the
  last 10 seconds.
- **macOS app.** `make build-mac` builds `Parley.app` (Apple silicon and Intel) with the core
  inside; `make package-mac` makes a disk image.
- **Polls (Telegram).** A poll or quiz shows its question and options instead of "[poll] …".
  One tap votes (with several answers allowed: mark them, then "Vote"); then each option shows
  its share, a quiz its right answer and explanation. Results update live; "Retract vote" in the
  message menu takes a vote back. Voting also works in channels.

### Changed

- **Window buttons and small controls match the other SelfHold apps.** The minimize, maximize and
  close buttons light up as softly as the nav links; long badge text ends with "…"; segmented
  controls keep their labels on one line on narrow phones.

### Fixed

- **Less CPU while idle.** The green status dot no longer pulses: it made the app redraw the
  whole window on every frame for as long as it was on screen, which cost about half a CPU core
  and made the app sluggish. Only the red error dot still pulses.
- **Window content in a quarter of the window** after closing or opening the laptop lid while
  the app was minimized. The window now gets its right size when it is restored.
- **VK: sending failed** with "cannot unmarshal object into Go value of type int64". VK now
  answers `messages.send` with an object (`message_id`, `cmid`) instead of a bare id; both forms
  are understood, as is the array that comes back when sending to several peers.
- **Mentions of people and chats in messages.** VK Teams showed them as `@[user@host]`; they now
  read as "@Name" (a group by its title; a name not known yet is asked for once). Slack showed
  channels without a label as their id (`#C0123…`) and user groups as raw markup; both now show
  their names. Telegram's @name mentions and mentions of people without one are links that
  open the person or chat in the app. VK also reads `[public…|…]` and `[event…|…]` mentions.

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

[Unreleased]: https://github.com/SelfHold/parley/compare/v0.8.0...HEAD
[0.8.0]: https://github.com/SelfHold/parley/compare/v0.7.1...v0.8.0
[0.7.1]: https://github.com/SelfHold/parley/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/SelfHold/parley/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/SelfHold/parley/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/SelfHold/parley/compare/v0.4.1...v0.5.0
[0.4.1]: https://github.com/SelfHold/parley/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/SelfHold/parley/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/SelfHold/parley/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/SelfHold/parley/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/SelfHold/parley/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/SelfHold/parley/releases/tag/v0.1.0
