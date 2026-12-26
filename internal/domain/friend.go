package domain

import "time"

const (
	DetailNone = "none"

	AnswerWait = "wait"
	AnswerYes  = "yes"
	AnswerNo   = "no"

	EntityFriend = "friend"

	MaxFriends       = 200
	MaxFriendInvites = 50
	MaxGuests        = 50
	FriendInviteTTL  = 30 * 24 * time.Hour

	// A share link that takes events is open to anyone who has it, so what one
	// link can leave unanswered in a calendar is capped.
	MaxPendingRequests = 25
	MaxRequestDuration = 24 * time.Hour
)

var FriendDetails = []string{DetailNone, DetailBusy, DetailTitles, DetailFull}

// Friend is the other side of a friendship as one user sees it.
type Friend struct {
	ID        ID
	Name      string
	Email     string
	Sees      string // what they see of mine
	Calendars []ID   // which of my calendars
	Shows     string // what they let me see
	Since     time.Time
}

type FriendInvite struct {
	ID         ID
	OwnerID    ID
	OwnerName  string
	OwnerEmail string
	Email      string
	ToUser     *ID
	Label      string
	Token      string
	TokenHash  []byte
	TokenEnc   []byte
	Detail     string
	Calendars  []ID
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

type Guest struct {
	EventID ID
	UserID  ID
	Name    string
	Status  string
}

// EventRequest is the contact somebody left when adding an event through a share link.
type EventRequest struct {
	EventID   ID
	ShareID   *ID
	Name      string
	Email     string
	Note      string
	Status    string
	CreatedAt time.Time
}

// Root is the event that carries the guests: the series master for an override.
func (e Event) Root() ID {
	if e.SeriesID != nil {
		return *e.SeriesID
	}
	return e.ID
}
