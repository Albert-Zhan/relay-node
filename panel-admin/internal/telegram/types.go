package telegram

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}
type Chat struct {
	ID          int64           `json:"id"`
	Type        string          `json:"type"`
	Title       string          `json:"title"`
	Permissions map[string]bool `json:"permissions"`
}
type Entity struct {
	Type string `json:"type"`
}
type Message struct {
	ID              int64    `json:"message_id"`
	Date            int64    `json:"date"`
	From            *User    `json:"from"`
	SenderChat      *Chat    `json:"sender_chat"`
	Chat            Chat     `json:"chat"`
	Text            string   `json:"text"`
	Caption         string   `json:"caption"`
	Entities        []Entity `json:"entities"`
	CaptionEntities []Entity `json:"caption_entities"`
	NewMembers      []User   `json:"new_chat_members"`
	LeftMember      *User    `json:"left_chat_member"`
	Reply           *Message `json:"reply_to_message"`
	MigrateTo       int64    `json:"migrate_to_chat_id"`
	MigrateFrom     int64    `json:"migrate_from_chat_id"`
}
type Callback struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}
type Member struct {
	User        User   `json:"user"`
	Status      string `json:"status"`
	CanRestrict bool   `json:"can_restrict_members"`
	CanInvite   bool   `json:"can_invite_users"`
	CanDelete   bool   `json:"can_delete_messages"`
	CanPin      bool   `json:"can_pin_messages"`
	IsMember    bool   `json:"is_member"`
}

func (m Member) Admin() bool { return m.Status == "creator" || m.Status == "administrator" }

type MemberUpdate struct {
	Chat Chat   `json:"chat"`
	From User   `json:"from"`
	Date int64  `json:"date"`
	Old  Member `json:"old_chat_member"`
	New  Member `json:"new_chat_member"`
}
type JoinRequest struct {
	Chat Chat  `json:"chat"`
	From User  `json:"from"`
	Date int64 `json:"date"`
}
type Update struct {
	ID       int64         `json:"update_id"`
	Message  *Message      `json:"message"`
	Edited   *Message      `json:"edited_message"`
	Callback *Callback     `json:"callback_query"`
	Member   *MemberUpdate `json:"chat_member"`
	Self     *MemberUpdate `json:"my_chat_member"`
	Join     *JoinRequest  `json:"chat_join_request"`
}
