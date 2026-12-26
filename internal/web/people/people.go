// Package people is the settings page about friends and the invites that make them.
package people

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/httpx"
	"github.com/Alexander-D-Karpov/calendar/internal/ratelimit"
	"github.com/Alexander-D-Karpov/calendar/internal/service"
	"github.com/Alexander-D-Karpov/calendar/internal/view"
	"github.com/Alexander-D-Karpov/calendar/internal/web"
)

const listPath = "/settings/people"

var (
	levels = []web.Option{
		{Value: domain.DetailBusy, Label: "Busy only"}, {Value: domain.DetailTitles, Label: "Titles"}, {Value: domain.DetailFull, Label: "Everything"},
	}
	levelsOrNone = append([]web.Option{{Value: domain.DetailNone, Label: "Nothing"}}, levels...)
)

type Deps struct {
	Site      *web.Server
	Friends   *service.Friends
	Calendars *service.Calendars
	Mail      service.Mailer
	Limiter   *ratelimit.Limiter
}

type Module struct {
	site    *web.Server
	friends *service.Friends
	cals    *service.Calendars
	mail    service.Mailer
	limiter *ratelimit.Limiter
}

func New(d Deps) *Module {
	return &Module{site: d.Site, friends: d.Friends, cals: d.Calendars, mail: d.Mail, limiter: d.Limiter}
}

func (m *Module) Routes(mux *http.ServeMux) {
	h, user := m.site.Handle, m.site.RequireUser
	limit := ratelimit.Middleware(m.limiter, ratelimit.ByIP, m.site.Fail)
	mux.Handle("GET "+listPath, h(m.index, user))
	mux.Handle("GET "+listPath+"/invite", h(m.newInvite, user))
	mux.Handle("POST "+listPath+"/invite", h(m.invite, user))
	mux.Handle("GET "+listPath+"/{id}/edit", h(m.edit, user))
	mux.Handle("POST "+listPath+"/{id}/edit", h(m.update, user))
	mux.Handle("POST "+listPath+"/{id}/level", h(m.level, user))
	mux.Handle("POST "+listPath+"/{id}/remove", h(m.remove, user))
	mux.Handle("POST "+listPath+"/invites/{id}/accept", h(m.acceptReceived, user))
	mux.Handle("POST "+listPath+"/invites/{id}/decline", h(m.declineReceived, user))
	mux.Handle("POST "+listPath+"/invites/{id}/cancel", h(m.cancel, user))
	mux.Handle("GET /invite/{token}", h(m.page, limit))
	mux.Handle("POST /invite/{token}", h(m.answer, limit, user))
}

type friendRow struct {
	domain.Friend
	Hex    string
	Letter string
	Gives  string
}

type inviteRow struct {
	domain.FriendInvite
	Who    string
	Letter string
	Level  string
	URL    string
}

type indexView struct {
	Friends  []friendRow
	Incoming []inviteRow
	Sent     []inviteRow
	Levels   []web.Option
	Colors   []string
	Compare  string
}

type calOption struct {
	ID      string
	Name    string
	Checked bool
}

type formView struct {
	Action    string
	Cancel    string
	Back      string
	Friend    string
	Levels    []web.Option
	Calendars []calOption
}

type inviteView struct {
	Token  string
	Who    string
	Level  string
	Gives  bool
	Own    bool
	Friend bool
	Levels []web.Option
}

func letter(s string) string {
	for _, r := range s {
		return strings.ToUpper(string(r))
	}
	return "?"
}

func (m *Module) index(w http.ResponseWriter, r *http.Request) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	ctx, id := r.Context(), v.User.ID
	friends, err := m.friends.List(ctx, id)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	incoming, err := m.friends.Incoming(ctx, id)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	sent, err := m.friends.Sent(ctx, id)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	iv := indexView{Levels: levelsOrNone}
	with := url.Values{"o": {"1"}}
	for i, f := range friends {
		hex := view.PeopleColors[i%len(view.PeopleColors)]
		iv.Friends = append(iv.Friends, friendRow{Friend: f, Hex: hex, Letter: letter(f.Name), Gives: web.LabelOf(levelsOrNone, f.Shows)})
		if !slices.Contains(iv.Colors, hex) {
			iv.Colors = append(iv.Colors, hex)
		}
		if i < view.MaxPeople {
			with.Add("with", f.ID.String())
		}
	}
	if len(friends) > 0 {
		iv.Compare = "/cal/week/" + v.Today().Format(domain.DateLayout) + "?" + with.Encode()
	}
	for _, i := range incoming {
		iv.Incoming = append(iv.Incoming, inviteRow{FriendInvite: i, Who: i.OwnerName, Letter: letter(i.OwnerName), Level: web.LabelOf(levelsOrNone, i.Detail)})
	}
	for _, i := range sent {
		row := inviteRow{FriendInvite: i, Who: i.Email, Level: web.LabelOf(levelsOrNone, i.Detail)}
		if i.ToUser == nil && i.Token != "" {
			row.URL = m.link(i.Token)
		}
		switch {
		case row.Who != "":
		case i.Label != "":
			row.Who = "Owner of the link “" + i.Label + "”"
		default:
			row.Who = "Invite link"
		}
		iv.Sent = append(iv.Sent, row)
	}
	m.site.Render(w, r, http.StatusOK, "settings/people", v.Page("settings/people", "People", iv))
}

func (m *Module) link(token string) string {
	return m.site.Config().App.URL("/invite/" + token)
}

func (m *Module) renderForm(w http.ResponseWriter, r *http.Request, v web.Viewer, status int, f *web.Form, fv formView, title string) {
	cals, err := m.cals.List(r.Context(), v.User.ID)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	for _, c := range cals {
		id := c.ID.String()
		fv.Calendars = append(fv.Calendars, calOption{ID: id, Name: c.Name, Checked: f.Has("cal", id)})
	}
	p := v.Page("settings/people", title, fv)
	p.Form = f
	m.site.RenderBlock(w, r, status, "settings/person_edit", web.Block(r, "person_form"), p)
}

func (m *Module) newInvite(w http.ResponseWriter, r *http.Request) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	cals, err := m.cals.List(r.Context(), v.User.ID)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	vals := url.Values{"level": {domain.DetailBusy}}
	for _, c := range cals {
		if !c.Hidden {
			vals.Add("cal", c.ID.String())
		}
	}
	m.renderForm(w, r, v, http.StatusOK, web.NewForm(vals), m.inviteForm(r), "Invite a friend")
}

func (m *Module) inviteForm(r *http.Request) formView {
	return formView{Action: listPath + "/invite", Cancel: listPath, Levels: levels}
}

func (m *Module) invite(w http.ResponseWriter, r *http.Request) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	f, ok := m.site.ParseForm(w, r)
	if !ok {
		return
	}
	inv, err := m.friends.Invite(r.Context(), v.User.ID, f.Get("email"), access(f))
	if err != nil {
		m.site.Retry(w, r, err, f, func(status int) { m.renderForm(w, r, v, status, f, m.inviteForm(r), "Invite a friend") })
		return
	}
	link := m.link(inv.Token)
	text := "Invite link created. Copy it below."
	if inv.Email != "" {
		text = "Invite sent."
		if m.site.Config().SMTP.Enabled() {
			m.mail(r.Context(), "friend_invite", inv.Email, v.User.Name()+" shares a calendar with you",
				v.User.Name()+" wants to share calendars with you in "+m.site.Config().App.Name+".\n\nOpen the invite:\n"+link+
					"\n\nIt works for 30 days. If you do not know this person, ignore this letter.\n")
		} else {
			text = "Invite created. Mail is off on this server, so copy the link below."
		}
	}
	m.site.Flash(w, r, "ok", text)
	m.site.Finish(w, r, listPath)
}

func access(f *web.Form) service.Access {
	return service.Access{Detail: f.Get("level"), Calendars: append([]string{}, f.Values["cal"]...)}
}

func (m *Module) loadFriend(w http.ResponseWriter, r *http.Request) (web.Viewer, domain.Friend, bool) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return v, domain.Friend{}, false
	}
	id, err := domain.ParseID(r.PathValue("id"))
	if err != nil {
		m.site.Fail(w, r, domain.ErrNotFound)
		return v, domain.Friend{}, false
	}
	f, err := m.friends.Get(r.Context(), v.User.ID, id)
	if err != nil {
		m.site.Fail(w, r, err)
		return v, domain.Friend{}, false
	}
	return v, f, true
}

func editForm(fr domain.Friend) formView {
	return formView{Action: listPath + "/" + fr.ID.String() + "/edit", Cancel: listPath, Friend: fr.Name, Levels: levelsOrNone}
}

func (m *Module) edit(w http.ResponseWriter, r *http.Request) {
	v, fr, ok := m.loadFriend(w, r)
	if !ok {
		return
	}
	vals := url.Values{"level": {fr.Sees}}
	for _, id := range fr.Calendars {
		vals.Add("cal", id.String())
	}
	m.renderForm(w, r, v, http.StatusOK, web.NewForm(vals), editForm(fr), "What "+fr.Name+" sees")
}

func (m *Module) update(w http.ResponseWriter, r *http.Request) {
	v, fr, ok := m.loadFriend(w, r)
	if !ok {
		return
	}
	f, ok := m.site.ParseForm(w, r)
	if !ok {
		return
	}
	if err := m.friends.SetAccess(r.Context(), v.User.ID, fr.ID, access(f)); err != nil {
		m.site.Retry(w, r, err, f, func(status int) { m.renderForm(w, r, v, status, f, editForm(fr), "What "+fr.Name+" sees") })
		return
	}
	m.site.Flash(w, r, "ok", "Saved.")
	m.site.Finish(w, r, listPath)
}

// level changes how much a friend sees and keeps the calendars.
func (m *Module) level(w http.ResponseWriter, r *http.Request) {
	v, fr, ok := m.loadFriend(w, r)
	if !ok {
		return
	}
	f, ok := m.site.ParseForm(w, r)
	if !ok {
		return
	}
	a := service.Access{Detail: f.Get("level")}
	for _, id := range fr.Calendars {
		a.Calendars = append(a.Calendars, id.String())
	}
	if len(a.Calendars) == 0 && a.Detail != domain.DetailNone {
		m.site.Flash(w, r, "info", "Choose the calendars first.")
		m.site.Redirect(w, r, listPath+"/"+fr.ID.String()+"/edit")
		return
	}
	m.done(w, r, m.friends.SetAccess(r.Context(), v.User.ID, fr.ID, a), "Saved.")
}

func (m *Module) remove(w http.ResponseWriter, r *http.Request) {
	v, fr, ok := m.loadFriend(w, r)
	if !ok {
		return
	}
	m.done(w, r, m.friends.Remove(r.Context(), v.User.ID, fr.ID), fr.Name+" is removed. Neither of you sees the other's calendar.")
}

func (m *Module) done(w http.ResponseWriter, r *http.Request, err error, text string) {
	if err != nil {
		msg := web.ErrorText(err)
		if msg == "" {
			m.site.Fail(w, r, err)
			return
		}
		m.site.Flash(w, r, "error", msg)
	} else {
		m.site.Flash(w, r, "ok", text)
	}
	m.site.Finish(w, r, listPath)
}

func (m *Module) acceptReceived(w http.ResponseWriter, r *http.Request) {
	m.received(w, r, func(ctx context.Context, user domain.ID, inv domain.FriendInvite, f *web.Form) (string, error) {
		return "You and " + inv.OwnerName + " share calendars now.", m.friends.Accept(ctx, user, inv, service.Access{Detail: f.Get("level")})
	})
}

func (m *Module) declineReceived(w http.ResponseWriter, r *http.Request) {
	m.received(w, r, func(ctx context.Context, _ domain.ID, inv domain.FriendInvite, _ *web.Form) (string, error) {
		return "Invite declined.", m.friends.Decline(ctx, inv)
	})
}

func (m *Module) received(w http.ResponseWriter, r *http.Request, do func(context.Context, domain.ID, domain.FriendInvite, *web.Form) (string, error)) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	f, ok := m.site.ParseForm(w, r)
	if !ok {
		return
	}
	id, err := domain.ParseID(r.PathValue("id"))
	if err != nil {
		m.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	inv, err := m.friends.Received(r.Context(), v.User.ID, id)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	text, err := do(r.Context(), v.User.ID, inv, f)
	m.done(w, r, err, text)
}

func (m *Module) cancel(w http.ResponseWriter, r *http.Request) {
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	id, err := domain.ParseID(r.PathValue("id"))
	if err != nil {
		m.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	m.done(w, r, m.friends.Cancel(r.Context(), v.User.ID, id), "Invite cancelled. The link no longer works.")
}

func (m *Module) open(w http.ResponseWriter, r *http.Request) (domain.FriendInvite, bool) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	httpx.SetReferrerPolicy(w, "no-referrer")
	inv, err := m.friends.Open(r.Context(), r.PathValue("token"))
	if err != nil {
		m.site.Fail(w, r, err)
		return inv, false
	}
	return inv, true
}

// page is what an invite link opens. It names the sender and the level, nothing
// from the calendar itself.
func (m *Module) page(w http.ResponseWriter, r *http.Request) {
	inv, ok := m.open(w, r)
	if !ok {
		return
	}
	iv := inviteView{
		Token: r.PathValue("token"), Who: inv.OwnerName, Level: strings.ToLower(web.LabelOf(levelsOrNone, inv.Detail)),
		Gives: inv.Detail != domain.DetailNone, Levels: levelsOrNone,
	}
	p := &web.Page{Title: inv.OwnerName + " shares a calendar with you", Data: iv}
	if v, err := m.site.Viewer(r); err == nil {
		p.User = &v.User
		iv.Own = v.User.ID == inv.OwnerID
		_, err := m.friends.Get(r.Context(), v.User.ID, inv.OwnerID)
		iv.Friend = err == nil
		p.Data = iv
	}
	p.Form = web.NewForm(url.Values{"level": {domain.DetailBusy}})
	m.site.Render(w, r, http.StatusOK, "invite", p)
}

func (m *Module) answer(w http.ResponseWriter, r *http.Request) {
	inv, ok := m.open(w, r)
	if !ok {
		return
	}
	v, err := m.site.Viewer(r)
	if err != nil {
		m.site.Fail(w, r, err)
		return
	}
	f, ok := m.site.ParseForm(w, r)
	if !ok {
		return
	}
	if f.Get("answer") == domain.AnswerNo {
		m.done(w, r, m.friends.Decline(r.Context(), inv), "Invite declined.")
		return
	}
	m.done(w, r, m.friends.Accept(r.Context(), v.User.ID, inv, service.Access{Detail: f.Get("level")}), "You and "+inv.OwnerName+" share calendars now.")
}
