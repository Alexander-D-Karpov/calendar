package service

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/clock"
	"github.com/Alexander-D-Karpov/calendar/internal/crypto"
	"github.com/Alexander-D-Karpov/calendar/internal/domain"
)

type FriendRepo interface {
	Friends(ctx context.Context, user domain.ID) ([]domain.Friend, error)
	Friend(ctx context.Context, user, friend domain.ID) (domain.Friend, error)
	SetFriendAccess(ctx context.Context, user, friend domain.ID, detail string, cals []domain.ID) error
	RemoveFriend(ctx context.Context, user, friend domain.ID) error
	SentInvites(ctx context.Context, owner domain.ID, now time.Time) ([]domain.FriendInvite, error)
	IncomingInvites(ctx context.Context, user domain.ID, now time.Time) ([]domain.FriendInvite, error)
	InviteByTokenHash(ctx context.Context, hash []byte, now time.Time) (domain.FriendInvite, error)
	CreateInvite(ctx context.Context, i domain.FriendInvite) (domain.FriendInvite, error)
	AcceptInvite(ctx context.Context, id, user domain.ID, detail string, cals []domain.ID, now time.Time) (domain.FriendInvite, error)
	DeleteInvite(ctx context.Context, id domain.ID) error
	CancelInvite(ctx context.Context, owner, id domain.ID) error
}

type Friends struct {
	repo  FriendRepo
	cals  CalendarRepo
	users UserRepo
	keys  *crypto.KeyRing
	clock clock.Clock
}

func NewFriends(repo FriendRepo, cals CalendarRepo, users UserRepo, keys *crypto.KeyRing, clk clock.Clock) *Friends {
	if clk == nil {
		clk = clock.New()
	}
	return &Friends{repo: repo, cals: cals, users: users, keys: keys, clock: clk}
}

// Access is what one person lets another see.
type Access struct {
	Detail    string
	Calendars []string
}

func (s *Friends) List(ctx context.Context, user domain.ID) ([]domain.Friend, error) {
	return s.repo.Friends(ctx, user)
}

// Calendars are somebody's calendars, for laying them over somebody else's.
func (s *Friends) Calendars(ctx context.Context, user domain.ID) ([]domain.Calendar, error) {
	return s.cals.ListCalendars(ctx, user)
}

func (s *Friends) Get(ctx context.Context, user, friend domain.ID) (domain.Friend, error) {
	return s.repo.Friend(ctx, user, friend)
}

func (s *Friends) SetAccess(ctx context.Context, user, friend domain.ID, a Access) error {
	ids, err := s.access(ctx, user, a)
	if err != nil {
		return err
	}
	return s.repo.SetFriendAccess(ctx, user, friend, a.Detail, ids)
}

func (s *Friends) Remove(ctx context.Context, user, friend domain.ID) error {
	return s.repo.RemoveFriend(ctx, user, friend)
}

func (s *Friends) Sent(ctx context.Context, user domain.ID) ([]domain.FriendInvite, error) {
	list, err := s.repo.SentInvites(ctx, user, s.clock.Now().UTC())
	if err != nil {
		return nil, err
	}
	for i := range list {
		if tok, err := s.keys.OpenString(list[i].TokenEnc, inviteAAD(list[i].ID)); err == nil {
			list[i].Token = tok
		}
	}
	return list, nil
}

func (s *Friends) Incoming(ctx context.Context, user domain.ID) ([]domain.FriendInvite, error) {
	return s.repo.IncomingInvites(ctx, user, s.clock.Now().UTC())
}

// Invite makes a link that turns whoever opens it into a friend. The answer is
// the same whether or not the address has an account, so the form cannot be
// used to find out who is registered.
func (s *Friends) Invite(ctx context.Context, user domain.ID, email string, a Access) (domain.FriendInvite, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var v domain.ValidationError
	if email != "" {
		addr, err := mail.ParseAddress(email)
		if err != nil || addr.Address != email || len(email) > 254 {
			v.Add("email", "must be an email address")
			return domain.FriendInvite{}, v.Err()
		}
		u, err := s.users.UserByID(ctx, user)
		if err != nil {
			return domain.FriendInvite{}, err
		}
		if strings.EqualFold(u.Email, email) {
			v.Add("email", "is your own address")
			return domain.FriendInvite{}, v.Err()
		}
	}
	ids, err := s.access(ctx, user, a)
	if err != nil {
		return domain.FriendInvite{}, err
	}
	return s.create(ctx, domain.FriendInvite{OwnerID: user, Email: email, Detail: a.Detail, Calendars: ids})
}

// InviteOwner asks the person behind a share link to become a friend. The label
// is the name of the link: its owner's address is not the visitor's to see.
func (s *Friends) InviteOwner(ctx context.Context, user domain.ID, sh domain.Share) error {
	if user == sh.OwnerID {
		return fmt.Errorf("%w: this is your own link", domain.ErrConflict)
	}
	if _, err := s.repo.Friend(ctx, user, sh.OwnerID); err == nil {
		return fmt.Errorf("%w: you are friends already", domain.ErrConflict)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	a := Access{Detail: domain.DetailBusy}
	ids, err := s.defaults(ctx, user)
	if err != nil {
		return err
	}
	owner := sh.OwnerID
	_, err = s.create(ctx, domain.FriendInvite{OwnerID: user, ToUser: &owner, Label: sh.Name, Detail: a.Detail, Calendars: ids})
	return err
}

func (s *Friends) create(ctx context.Context, i domain.FriendInvite) (domain.FriendInvite, error) {
	now := s.clock.Now().UTC()
	sent, err := s.repo.SentInvites(ctx, i.OwnerID, now)
	if err != nil {
		return domain.FriendInvite{}, err
	}
	if len(sent) >= domain.MaxFriendInvites {
		return domain.FriendInvite{}, fmt.Errorf("%w: at most %d invites can wait for an answer", domain.ErrConflict, domain.MaxFriendInvites)
	}
	if err := s.room(ctx, i.OwnerID); err != nil {
		return domain.FriendInvite{}, err
	}
	i.ID = domain.NewID()
	i.Token = crypto.RandomToken(shareTokenBytes)
	i.TokenHash = crypto.HashToken(i.Token)
	i.TokenEnc = s.keys.SealString(i.Token, inviteAAD(i.ID))
	i.CreatedAt, i.ExpiresAt = now, now.Add(domain.FriendInviteTTL)
	return s.repo.CreateInvite(ctx, i)
}

func (s *Friends) room(ctx context.Context, user domain.ID) error {
	list, err := s.repo.Friends(ctx, user)
	if err != nil {
		return err
	}
	if len(list) >= domain.MaxFriends {
		return fmt.Errorf("%w: an account can have at most %d friends", domain.ErrConflict, domain.MaxFriends)
	}
	return nil
}

func (s *Friends) Open(ctx context.Context, token string) (domain.FriendInvite, error) {
	if !ValidShareToken(token) {
		return domain.FriendInvite{}, domain.ErrNotFound
	}
	return s.repo.InviteByTokenHash(ctx, crypto.HashToken(token), s.clock.Now().UTC())
}

// Received finds an invite addressed to the user.
func (s *Friends) Received(ctx context.Context, user, id domain.ID) (domain.FriendInvite, error) {
	list, err := s.Incoming(ctx, user)
	if err != nil {
		return domain.FriendInvite{}, err
	}
	i := slices.IndexFunc(list, func(x domain.FriendInvite) bool { return x.ID == id })
	if i < 0 {
		return domain.FriendInvite{}, domain.ErrNotFound
	}
	return list[i], nil
}

func (s *Friends) Accept(ctx context.Context, user domain.ID, inv domain.FriendInvite, a Access) error {
	if inv.OwnerID == user {
		return fmt.Errorf("%w: this is your own invite", domain.ErrConflict)
	}
	var ids []domain.ID
	var err error
	if a.Calendars == nil {
		if err = checkDetail(a.Detail); err == nil {
			ids, err = s.defaults(ctx, user)
		}
	} else {
		ids, err = s.access(ctx, user, a)
	}
	if err != nil {
		return err
	}
	if err := s.room(ctx, user); err != nil {
		return err
	}
	_, err = s.repo.AcceptInvite(ctx, inv.ID, user, a.Detail, ids, s.clock.Now().UTC())
	return err
}

func (s *Friends) Decline(ctx context.Context, inv domain.FriendInvite) error {
	return s.repo.DeleteInvite(ctx, inv.ID)
}

func (s *Friends) Cancel(ctx context.Context, user, id domain.ID) error {
	return s.repo.CancelInvite(ctx, user, id)
}

func checkDetail(detail string) error {
	var v domain.ValidationError
	if !slices.Contains(domain.FriendDetails, detail) {
		v.Addf("detail", "must be one of %s", strings.Join(domain.FriendDetails, ", "))
	}
	return v.Err()
}

func (s *Friends) access(ctx context.Context, user domain.ID, a Access) ([]domain.ID, error) {
	if err := checkDetail(a.Detail); err != nil {
		return nil, err
	}
	ids, known, err := calendarIDs(ctx, s.cals, user, a.Calendars)
	if err != nil {
		return nil, err
	}
	var v domain.ValidationError
	switch {
	case !known:
		v.Add("calendars", "contains an unknown calendar")
	case len(ids) == 0 && a.Detail != domain.DetailNone:
		v.Add("calendars", "choose at least one calendar")
	}
	return ids, v.Err()
}

func (s *Friends) defaults(ctx context.Context, user domain.ID) ([]domain.ID, error) {
	list, err := s.cals.ListCalendars(ctx, user)
	if err != nil {
		return nil, err
	}
	out := []domain.ID{}
	for _, c := range list {
		if !c.Hidden {
			out = append(out, c.ID)
		}
	}
	return out, nil
}

func inviteAAD(id domain.ID) []byte {
	return crypto.AAD("friend_invite", id.String())
}
