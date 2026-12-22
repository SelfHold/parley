package discord

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SelfHold/parley/core/model"
)

// Permission bits (docs: Permissions → Bitwise Permission Flags).
const (
	permAdmin          = 1 << 3
	permView           = 1 << 10
	permSend           = 1 << 11
	permManageMessages = 1 << 13
	permHistory        = 1 << 16
)

// guild is what the session knows of a server.
type guild struct {
	id, name, icon, owner string
	roles                 map[string]uint64 // role id → permissions
	roleNames             map[string]string
	selfRoles             []string
	rolesKnown            bool // selfRoles came from Discord (else only @everyone is assumed)
	channels              map[string]*wChannel
	muted                 bool
	mutedChannels         map[string]bool
}

// readState is how far the account read a channel. UNVERIFIED (user
// accounts only): READY's read_state.
type readState struct {
	lastRead string
	mentions int
}

// state is the account's servers and channels, from READY and the events
// after it, or read over REST when there is no gateway yet. Guarded by
// session.mu.
type state struct {
	guilds  map[string]*guild
	dms     map[string]*wChannel
	reads   map[string]readState // only for a user account
	mutedDM map[string]bool
	skip    map[string]bool // channels that are not chats (threads, voice)
}

func newState() *state {
	return &state{guilds: map[string]*guild{}, dms: map[string]*wChannel{}, reads: map[string]readState{}, mutedDM: map[string]bool{}, skip: map[string]bool{}}
}

func parsePerm(s string) uint64 {
	n, _ := strconv.ParseUint(s, 10, 64)
	return n
}

func newGuild(g wGuild) *guild {
	out := &guild{id: g.ID, name: g.Name, icon: g.Icon, owner: g.OwnerID, roles: map[string]uint64{}, roleNames: map[string]string{}, channels: map[string]*wChannel{}, mutedChannels: map[string]bool{}}
	for _, r := range g.Roles {
		out.roles[r.ID] = parsePerm(r.Permissions)
		out.roleNames[r.ID] = r.Name
	}
	for i := range g.Channels {
		c := g.Channels[i]
		c.GuildID = g.ID
		out.channels[c.ID] = &c
	}
	return out
}

// setGuild puts a full guild (GUILD_CREATE, READY of a user) into the
// state, keeping what the old one knew of the account's roles and mutes.
func (st *state) setGuild(g wGuild, selfID string) *guild {
	ng := newGuild(g)
	if old, ok := st.guilds[g.ID]; ok {
		ng.selfRoles, ng.rolesKnown = old.selfRoles, old.rolesKnown
		ng.muted, ng.mutedChannels = old.muted, old.mutedChannels
	}
	for _, m := range g.Members {
		if m.User != nil && m.User.ID == selfID {
			ng.selfRoles, ng.rolesKnown = m.Roles, true
		}
	}
	st.guilds[g.ID] = ng
	return ng
}

// isChat tells the channel types Parley shows as chats: text and
// announcement channels of a server, direct and group DMs.
func isChat(typ int) bool {
	return typ == chanText || typ == chanAnnouncement || typ == chanDM || typ == chanGroupDM
}

// perms computes the account's permissions in a channel (docs:
// Permissions → Permission Overwrites).
func (g *guild) perms(c *wChannel, selfID string) uint64 {
	if g.owner == selfID {
		return ^uint64(0)
	}
	p := g.roles[g.id] // @everyone
	for _, r := range g.selfRoles {
		p |= g.roles[r]
	}
	if p&permAdmin != 0 {
		return ^uint64(0)
	}
	var roleAllow, roleDeny uint64
	for _, o := range c.Overwrites {
		switch {
		case o.ID == g.id:
			p = p&^parsePerm(o.Deny) | parsePerm(o.Allow)
		case o.Type == 0 && slices.Contains(g.selfRoles, o.ID):
			roleAllow |= parsePerm(o.Allow)
			roleDeny |= parsePerm(o.Deny)
		}
	}
	p = p&^roleDeny | roleAllow
	for _, o := range c.Overwrites {
		if o.Type == 1 && o.ID == selfID {
			p = p&^parsePerm(o.Deny) | parsePerm(o.Allow)
		}
	}
	return p
}

// visible tells whether the account sees a channel of g. While its roles
// are unknown only what @everyone may see is known for sure, so the rest
// is shown too rather than hidden: reading it fails if it is not allowed.
func (g *guild) visible(c *wChannel, selfID string) bool {
	if !g.rolesKnown {
		return true
	}
	p := g.perms(c, selfID)
	return p&permView != 0 && p&permHistory != 0
}

// snowflakeTime is when a Discord id was made.
func snowflakeTime(id string) time.Time {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 {
		return time.Time{}
	}
	return time.UnixMilli(int64(n>>22) + 1420070400000)
}

// newer tells whether snowflake a is after b.
func newer(a, b string) bool {
	if len(a) != len(b) {
		return len(a) > len(b)
	}
	return a > b
}

// unread is the unread count of a channel as far as the read state tells
// (-1: unknown). Discord counts mentions, not messages: in a DM every
// message is one; in a server an unread channel without mentions counts 1.
func (st *state) unread(c *wChannel, known bool) int {
	if !known {
		return -1
	}
	r, ok := st.reads[c.ID]
	if !ok {
		if c.LastMessageID == "" {
			return 0
		}
		return -1
	}
	if c.LastMessageID == "" || !newer(c.LastMessageID, r.lastRead) {
		return 0
	}
	return max(r.mentions, 1)
}

func groupTitle(c *wChannel) string {
	if c.Name != "" {
		return c.Name
	}
	names := make([]string, 0, len(c.Recipients))
	for _, u := range c.Recipients {
		names = append(names, u.displayName())
	}
	return strings.Join(names, ", ")
}

// chatOf converts a channel the account sees (a copy, s.mu not held);
// reads tells whether the read states are known (a user account after
// READY).
func (s *session) chatOf(c *wChannel, reads bool) model.Chat {
	out := model.Chat{
		ID: c.ID, Updated: snowflakeTime(c.LastMessageID), Access: model.AccessWrite,
		Folders: []string{}, NoDeleteForMe: true,
	}
	s.mu.Lock()
	st := s.st
	out.Unread = st.unread(c, reads)
	switch c.Type {
	case chanDM, chanGroupDM:
		out.Muted = st.mutedDM[c.ID]
	default:
		out.Kind = model.ChatGroup
		if c.Type == chanAnnouncement {
			out.Kind = model.ChatChannel
		}
		out.Title = "#" + c.Name
		if g := st.guilds[c.GuildID]; g != nil {
			out.Title += " · " + g.name
			if g.icon != "" {
				out.Avatar = s.p.CDNURL + "icons/" + g.id + "/" + g.icon + ".png?size=128"
			}
			out.Folders = []string{g.id}
			out.Muted = g.muted || g.mutedChannels[c.ID]
			if g.rolesKnown {
				p := g.perms(c, s.selfID)
				if p&permSend == 0 {
					out.Access = model.AccessRead
				}
				out.DeleteAny = p&permManageMessages != 0
			}
		}
	}
	s.mu.Unlock()
	switch c.Type {
	case chanDM:
		out.Kind = model.ChatDirect
		if len(c.Recipients) > 0 {
			u := s.user(c.Recipients[0])
			out.Title, out.Avatar = u.Name, u.Avatar
		}
	case chanGroupDM:
		out.Kind = model.ChatGroup
		out.Title = groupTitle(c)
		if c.Icon != "" {
			out.Avatar = s.p.CDNURL + "channel-icons/" + c.ID + "/" + c.Icon + ".png?size=128"
		}
	}
	if out.Updated.IsZero() {
		out.Updated = snowflakeTime(c.ID)
	}
	return out
}

// sortChats puts the latest activity first.
func sortChats(out []model.Chat) {
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Updated.Equal(out[j].Updated) {
			return out[i].Updated.After(out[j].Updated)
		}
		return out[i].ID < out[j].ID
	})
}

// findChannel returns a chat channel of the state.
func (st *state) findChannel(id string) *wChannel {
	if c, ok := st.dms[id]; ok {
		return c
	}
	for _, g := range st.guilds {
		if c, ok := g.channels[id]; ok {
			return c
		}
	}
	return nil
}

// putChannel adds or replaces a channel; it reports whether it is a chat.
func (st *state) putChannel(c wChannel) bool {
	if !isChat(c.Type) {
		st.skip[c.ID] = true
		return false
	}
	if c.GuildID == "" {
		if old, ok := st.dms[c.ID]; ok && c.LastMessageID == "" {
			c.LastMessageID = old.LastMessageID
		}
		st.dms[c.ID] = &c
		return true
	}
	g, ok := st.guilds[c.GuildID]
	if !ok {
		return false
	}
	if old, ok := g.channels[c.ID]; ok && c.LastMessageID == "" {
		c.LastMessageID = old.LastMessageID
	}
	g.channels[c.ID] = &c
	return true
}

func (st *state) dropChannel(id string) {
	delete(st.dms, id)
	for _, g := range st.guilds {
		delete(g.channels, id)
	}
}

// folders is one chat folder per server, sorted by name.
func (st *state) folders() []model.ChatFolder {
	out := make([]model.ChatFolder, 0, len(st.guilds))
	for _, g := range st.guilds {
		out = append(out, model.ChatFolder{ID: g.id, Title: g.name})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Title), strings.ToLower(out[j].Title)
		if a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	return out
}
