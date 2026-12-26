//go:build integration

package pg

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/clock"
	"github.com/Alexander-D-Karpov/calendar/internal/crypto"
	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/service"
	"github.com/Alexander-D-Karpov/calendar/internal/testutil/pgtest"
)

type circle struct {
	*Store
	friends *service.Friends
	guests  *service.Guests
	events  *service.Events
	shares  *service.Shares
	notices []domain.Notice
	letters []string
}

func newCircle(t *testing.T) *circle {
	t.Helper()
	c := &circle{Store: New(pgtest.New(t).Pool)}
	keys, err := crypto.NewKeyRing(map[uint32][]byte{1: bytes.Repeat([]byte{7}, crypto.KeySize)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.New()
	c.friends = service.NewFriends(c.Store, c.Store, c.Store, keys, clk)
	c.events = service.NewEvents(c.Store, c.Store, c.Store, clk, 5000)
	c.shares = service.NewShares(c.Store, c.Store, keys, clk)
	c.guests = service.NewGuests(service.GuestsOptions{
		Repo: c.Store, Events: c.events, Friends: c.friends, Users: c.Store, Clock: clk, BaseURL: "https://calendar.test",
		Notify: func(_ context.Context, n domain.Notice) { c.notices = append(c.notices, n) },
		Mail:   func(_ context.Context, _, to, subject, _ string) { c.letters = append(c.letters, to+": "+subject) },
	})
	return c
}

func (c *circle) user(t *testing.T, email string) (domain.ID, string) {
	t.Helper()
	u, err := c.CreateUser(context.Background(), domain.NewUser{ID: domain.NewID(), Email: email, Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	cals, err := c.ListCalendars(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID, cals[0].ID.String()
}

func (c *circle) befriend(t *testing.T, a, b domain.ID, cal string) {
	t.Helper()
	ctx := context.Background()
	inv, err := c.friends.Invite(ctx, a, "", service.Access{Detail: domain.DetailTitles, Calendars: []string{cal}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.friends.Open(ctx, inv.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.friends.Accept(ctx, b, got, service.Access{Detail: domain.DetailBusy}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.friends.Open(ctx, inv.Token); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("an invite works once, err = %v", err)
	}
}

func (c *circle) event(t *testing.T, owner domain.ID, title string, start time.Time) domain.Event {
	t.Helper()
	e, err := c.events.Create(context.Background(), owner, domain.EventPatch{
		Title: domain.Some(title), Start: domain.Some(start.Format(time.RFC3339)), End: domain.Some(start.Add(time.Hour).Format(time.RFC3339)), Timezone: domain.Some("UTC"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (c *circle) answer(t *testing.T, e domain.Event, user domain.ID) string {
	t.Helper()
	p, err := c.guests.Party(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	return p.Answer(user)
}

func TestFriendship(t *testing.T) {
	ctx := context.Background()
	c := newCircle(t)
	sasha, cal := c.user(t, "sasha@example.com")
	anya, _ := c.user(t, "anya@example.com")
	eve, _ := c.user(t, "eve@example.com")

	if _, err := c.friends.Invite(ctx, sasha, "sasha@example.com", service.Access{Detail: domain.DetailBusy, Calendars: []string{cal}}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("inviting oneself: %v", err)
	}
	if _, err := c.friends.Invite(ctx, anya, "", service.Access{Detail: domain.DetailBusy, Calendars: []string{cal}}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("sharing somebody else's calendar: %v", err)
	}
	if _, err := c.friends.Invite(ctx, sasha, "ANYA@example.com", service.Access{Detail: domain.DetailBusy, Calendars: []string{cal}}); err != nil {
		t.Fatal(err)
	}
	if in, err := c.friends.Incoming(ctx, anya); err != nil || len(in) != 0 {
		t.Fatalf("an address nobody confirmed proves nothing: %+v %v", in, err)
	}
	if _, err := c.pool.Exec(ctx, `UPDATE users SET email_verified_at = now() WHERE id = $1`, anya); err != nil {
		t.Fatal(err)
	}
	in, err := c.friends.Incoming(ctx, anya)
	if err != nil || len(in) != 1 || in[0].OwnerID != sasha {
		t.Fatalf("incoming = %+v %v", in, err)
	}
	if _, err := c.friends.Received(ctx, eve, in[0].ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("an invite is for its addressee, err = %v", err)
	}
	if err := c.friends.Decline(ctx, in[0]); err != nil {
		t.Fatal(err)
	}

	c.befriend(t, sasha, anya, cal)
	f, err := c.friends.Get(ctx, anya, sasha)
	if err != nil || f.Shows != domain.DetailTitles || f.Sees != domain.DetailBusy || len(f.Calendars) != 1 {
		t.Fatalf("anya's side = %+v %v", f, err)
	}
	if err := c.friends.SetAccess(ctx, sasha, anya, service.Access{Detail: domain.DetailNone}); err != nil {
		t.Fatal(err)
	}
	if f, _ := c.friends.Get(ctx, anya, sasha); f.Shows != domain.DetailNone {
		t.Fatalf("shows = %s", f.Shows)
	}
	if err := c.friends.Remove(ctx, anya, sasha); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]domain.ID{{sasha, anya}, {anya, sasha}} {
		if _, err := c.friends.Get(ctx, pair[0], pair[1]); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("one removal ends both sides, err = %v", err)
		}
	}
}

func TestSharedEvent(t *testing.T) {
	ctx := context.Background()
	c := newCircle(t)
	sasha, cal := c.user(t, "sasha@example.com")
	anya, _ := c.user(t, "anya@example.com")
	eve, _ := c.user(t, "eve@example.com")
	c.befriend(t, sasha, anya, cal)

	start := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Hour)
	e := c.event(t, sasha, "Lunch", start)
	if err := c.guests.Set(ctx, e, []string{eve.String()}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("only friends can be invited, err = %v", err)
	}
	if err := c.guests.Set(ctx, e, []string{anya.String()}); err != nil {
		t.Fatal(err)
	}
	if len(c.notices) != 1 || c.notices[0].OwnerID != anya {
		t.Fatalf("notices = %+v", c.notices)
	}
	seen := func() int {
		occs, err := c.guests.Occurrences(ctx, anya, start.Add(-time.Hour), start.Add(72*time.Hour), time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		return len(occs)
	}
	if seen() != 1 || c.answer(t, e, anya) != domain.AnswerWait {
		t.Fatal("the event is in the guest's calendar before any answer")
	}
	if _, err := c.guests.Get(ctx, eve, e.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a stranger opened it, err = %v", err)
	}
	if err := c.guests.Answer(ctx, eve, e.ID, domain.AnswerYes); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a stranger answered, err = %v", err)
	}
	if err := c.guests.Answer(ctx, anya, e.ID, domain.AnswerYes); err != nil || c.answer(t, e, anya) != domain.AnswerYes {
		t.Fatalf("answer: %v", err)
	}

	renamed, err := c.events.Update(ctx, sasha, e.ID, domain.EventPatch{Title: domain.Some("Late lunch")}, service.Edit{})
	if err != nil || c.answer(t, renamed, anya) != domain.AnswerYes {
		t.Fatalf("a new title must keep the answer: %v", err)
	}
	moved, err := c.events.Update(ctx, sasha, e.ID, domain.EventPatch{
		Start: domain.Some(start.Add(time.Hour).Format(time.RFC3339)), End: domain.Some(start.Add(2 * time.Hour).Format(time.RFC3339)),
	}, service.Edit{})
	if err != nil || c.answer(t, moved, anya) != domain.AnswerWait {
		t.Fatalf("a new time must ask again: %v", err)
	}
	if err := c.guests.Answer(ctx, anya, e.ID, domain.AnswerNo); err != nil || seen() != 0 {
		t.Fatalf("a declined event leaves the calendar: %v", err)
	}
	if err := c.events.Delete(ctx, sasha, e.ID, service.Edit{Scope: domain.ScopeAll}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.guests.Get(ctx, anya, e.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted for everyone, err = %v", err)
	}
}

func TestEventsThroughShareLink(t *testing.T) {
	ctx := context.Background()
	c := newCircle(t)
	sasha, cal := c.user(t, "sasha@example.com")
	anya, _ := c.user(t, "anya@example.com")
	from := time.Now().UTC().Truncate(24 * time.Hour)
	sh, err := c.shares.Create(ctx, sasha, domain.SharePatch{
		Name: domain.Some("Week"), View: domain.Some("week"), Period: domain.Some(from.Format(domain.DateLayout)), Calendars: domain.Some([]string{cal}),
	})
	if err != nil {
		t.Fatal(err)
	}
	req := service.Request{Share: sh, Title: "Call", Start: from.Add(50 * time.Hour), End: from.Add(51 * time.Hour), TZ: "UTC", Name: "Igor", Email: "igor@example.com", From: from, Until: from.Add(7 * 24 * time.Hour)}
	if _, err := c.guests.Leave(ctx, req); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("links do not take events by default, err = %v", err)
	}
	if sh, err = c.shares.Update(ctx, sasha, sh.ID, domain.SharePatch{AllowEvents: domain.Some(true)}, ""); err != nil {
		t.Fatal(err)
	}
	req.Share = sh
	late := req
	late.Start, late.End = req.Until.Add(time.Hour), req.Until.Add(2*time.Hour)
	if _, err := c.guests.Leave(ctx, late); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("outside the period, err = %v", err)
	}

	e, err := c.guests.Leave(ctx, req)
	if err != nil || e.OwnerID != sasha || e.Status != domain.StatusTentative {
		t.Fatalf("leave = %+v %v", e, err)
	}
	if err := c.guests.Answer(ctx, sasha, e.ID, domain.AnswerYes); err != nil {
		t.Fatal(err)
	}
	events, reqs, err := c.guests.Left(ctx, sh, []domain.ID{e.ID})
	if err != nil || len(events) != 1 || events[0].Status != domain.StatusConfirmed || reqs[e.ID].Status != domain.AnswerYes {
		t.Fatalf("left = %+v %+v %v", events, reqs, err)
	}
	if len(c.letters) != 1 || c.letters[0] != "igor@example.com: sasha accepted: Call" {
		t.Fatalf("letters = %v", c.letters)
	}

	second, err := c.guests.Leave(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.guests.Withdraw(ctx, sh, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.events.Get(ctx, sasha, second.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("withdrawn, err = %v", err)
	}
	other := c.event(t, sasha, "Private", from.Add(30*time.Hour))
	if err := c.guests.Withdraw(ctx, sh, other.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a visitor removed the owner's own event, err = %v", err)
	}

	joined, err := c.guests.Join(ctx, anya, req)
	if err != nil || joined.OwnerID != anya || c.answer(t, joined, sasha) != domain.AnswerWait {
		t.Fatalf("join = %+v %v", joined, err)
	}
	if err := c.friends.InviteOwner(ctx, anya, sh); err != nil {
		t.Fatal(err)
	}
	if in, err := c.friends.Incoming(ctx, sasha); err != nil || len(in) != 1 || in[0].OwnerID != anya {
		t.Fatalf("incoming = %+v %v", in, err)
	}
}
