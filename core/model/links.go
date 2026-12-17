package model

// LinkTarget is what a messenger's own link names (an invite, a public
// name): a chat the account can open now, or a chat to join.
type LinkTarget struct {
	// Chat is set when the account can open the chat now: it is in it, or
	// the link names a person. The rest is then empty.
	Chat *Chat
	// A chat to join: what the invite or the public chat shows of itself.
	Title   string
	About   string
	Avatar  string // media ref; empty: none
	Kind    ChatKind
	Members int // 0: unknown
	// Request: joining sends a request that the chat's admins approve.
	// After a join, Request without Chat means the request was sent.
	Request bool
	// MessageID: the link names a message of Chat, to show it there.
	MessageID string
}
