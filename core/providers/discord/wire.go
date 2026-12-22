package discord

import (
	"encoding/json"
	"strings"
)

// The gateway's READY. For a bot it is documented: the user, the session
// id, the resume address and the guilds as "unavailable" stubs that
// GUILD_CREATE fills in.
//
// UNVERIFIED: what a user account's READY carries, as the web client is
// known to get it: full guilds (channels, roles), private_channels,
// read_state, user_guild_settings and merged_members. Discord does not
// document any of it, and its shape has changed over time (lists that
// became {"entries": [...]}), so each part is read leniently and one that
// does not parse is left out: the chat list then has no unread counts or
// mutes, or the session reads the guilds over REST.
type wReady struct {
	SessionID     string          `json:"session_id"`
	ResumeURL     string          `json:"resume_gateway_url"`
	User          wUser           `json:"user"`
	Guilds        []wGuild        `json:"guilds"`
	Private       []wChannel      `json:"private_channels"`
	ReadState     json.RawMessage `json:"read_state"`
	GuildSettings json.RawMessage `json:"user_guild_settings"`
	MergedMembers [][]wMergedMem  `json:"merged_members"`
}

// wMergedMem is the account's own member of a guild in READY's
// merged_members, one list per guild in the order of READY's guilds.
type wMergedMem struct {
	UserID string   `json:"user_id"`
	Roles  []string `json:"roles"`
}

type wReadState struct {
	ID            string          `json:"id"` // the channel
	LastMessageID json.RawMessage `json:"last_message_id"`
	MentionCount  int             `json:"mention_count"`
}

type wGuildSettings struct {
	GuildID   *string `json:"guild_id"` // null: the settings of DMs
	Muted     bool    `json:"muted"`
	Overrides []struct {
		ChannelID string `json:"channel_id"`
		Muted     bool   `json:"muted"`
	} `json:"channel_overrides"`
}

// entries reads a list that is either a JSON array or {"entries": [...]}.
func entries[T any](raw json.RawMessage) []T {
	if len(raw) == 0 {
		return nil
	}
	var list []T
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	var wrapped struct {
		Entries []T `json:"entries"`
	}
	if json.Unmarshal(raw, &wrapped) == nil {
		return wrapped.Entries
	}
	return nil
}

// snowflakeOf reads an id that may come as a string or a number (a
// number is not read as a float: snowflakes do not fit one).
func snowflakeOf(raw json.RawMessage) string {
	v := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if v == "null" {
		return ""
	}
	return v
}

// applyReady puts a READY into the state and tells whether it carried
// what a user account's READY has (read states).
func (st *state) applyReady(r wReady, selfID string) (reads bool) {
	for _, c := range r.Private {
		st.putChannel(c)
	}
	for i, g := range r.Guilds {
		if g.Unavailable || g.Name == "" {
			continue
		}
		ng := st.setGuild(g, selfID)
		if i < len(r.MergedMembers) {
			for _, m := range r.MergedMembers[i] {
				if m.UserID == selfID {
					ng.selfRoles, ng.rolesKnown = m.Roles, true
				}
			}
		}
	}
	if rs := entries[wReadState](r.ReadState); rs != nil {
		reads = true
		for _, e := range rs {
			if e.ID != "" {
				st.reads[e.ID] = readState{lastRead: snowflakeOf(e.LastMessageID), mentions: e.MentionCount}
			}
		}
	}
	for _, gs := range entries[wGuildSettings](r.GuildSettings) {
		if gs.GuildID == nil {
			for _, o := range gs.Overrides {
				st.mutedDM[o.ChannelID] = o.Muted
			}
			continue
		}
		if g, ok := st.guilds[*gs.GuildID]; ok {
			g.muted = gs.Muted
			for _, o := range gs.Overrides {
				g.mutedChannels[o.ChannelID] = o.Muted
			}
		}
	}
	return reads
}
