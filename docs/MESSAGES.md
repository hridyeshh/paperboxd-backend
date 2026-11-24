# Messages (DMs)

Plain 1:1 messaging. What makes it Paperboxd is what you can attach: a book, a list, a thought, a profile, or a Fusion. Photos, videos, GIFs and stickers ride the same attachment path. The object starts the conversation, and the conversation can go anywhere after that.

API reference: `MOBILE_API.md` §3.13. Schema: `migrations/000057_messages.up.sql`. Code: `internal/service/messages.go`, `internal/handler/messages.go`.

## Rules

- **Inbox or Requests.** A new conversation goes to the recipient's inbox if they already follow the sender, and to Requests otherwise. Replying to a request, or tapping Accept, moves it to the inbox.
- **Spam caps.** Until a request is accepted, the sender can send 3 messages. A reader can start 20 new conversations per rolling day. `POST /messages` is limited to 30/min.
- **Blocks.** A block in either direction hides the conversation from both readers and refuses sends. The existing block endpoint handles it; there is no DM-specific block.
- **Attachments.** The server builds each card's `snapshot` at send time; the client never sends one. Other readers' lists and thoughts can only be shared when their account is public, so a card never shows the recipient something the owner hasn't made public. Sending your own private list grants the recipient access, which is the same thing the old list share did. Private thoughts can't be sent. Only a Fusion's two readers can send it.
- **Media.** Photos and videos upload first (`POST /messages/media` → Cloudinary `paperboxd/messages/<user id>/`, row in `message_media`), then the send attaches the returned id; only the uploader can attach it. GIFs and stickers are GIPHY ids, looked up at send time so the server builds their snapshot too (`GIPHY_API_KEY`; unset turns the picker off). GIFs and stickers stay out of the Shared tab.
- **Unsend** blanks the body and deletes the attachments. The row stays behind as a "Message unsent" marker.
- **Delete chat** sets `cleared_at` for the caller only. A new message brings the conversation back, starting from that message.
- **Reports.** `content_type: "message"` copies the body into the report on the server, so unsending after a report doesn't erase the evidence.
- **Account deletion.** Everything cascades when the nightly purge hard-deletes the user. Until then, soft-deleted users are filtered out of every read.

## Web

The web has DMs too (`/inbox` in the paperboxd repo). The browser can't read the httpOnly token, so it calls `/api/dm/<path>`, a Next.js route that forwards only `/messages/*` and `/conversations/*` to `/api/v1/*` with the cookie's Bearer token. It polls like the apps. Web sends text, books, photos (downscaled to ≤2048px JPEG in the browser), GIFs and stickers; it renders every attachment kind. It doesn't upload videos: Vercel caps a request body at 4.5 MB, so video needs direct-to-Go uploads first. The privacy line ("stored on our servers, not end-to-end encrypted, deleted with your account") is in `docs/PRIVACY_POLICY.md` §3 and §8 and in the web inbox.

## Delivery

Delivery is polling only. An open chat polls `GET /conversations/{id}/messages?after=<last id>` about every 4s. The header badge polls `GET /conversations/badge` on foreground and about every 30s.

## Not built yet

- **Push.** It waits for Paperboxd Pvt Ltd, the Apple Developer Program and Google Play. The `device_tokens` table and `POST /api/mobile/users/me/device-token` exist, but no app sends a token yet; update `docs/PRIVACY_POLICY.md` §3 when one does. Push hooks into `MessageService.Send` after commit: notify the recipient unless they muted the conversation, push only the first message of a request, and collapse notifications per conversation. `muted` already exists and only affects the badge today.
- **Retire the old share.** `POST /books/{id}/share` (`shared_book` activity) has no callers, and the web version sends the wrong field name. Delete it once the apps' "Send" ships.
- **Media cleanup.** Unsend and account deletion remove the attachment rows, but the file stays on Cloudinary (and its `message_media` row stays until the account purge), which also keeps the evidence for a report. Uploads that are never sent are never swept. Add a Cloudinary destroy on unsend/purge before the privacy policy promises deletion of media.
- Groups, reactions, typing indicators, edits and realtime sockets are all out of scope for v1.
