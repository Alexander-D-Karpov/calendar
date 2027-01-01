package account

import (
	"context"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/Alexander-D-Karpov/calendar/internal/auth"
	"github.com/Alexander-D-Karpov/calendar/internal/crypto"
	"github.com/Alexander-D-Karpov/calendar/internal/domain"
	"github.com/Alexander-D-Karpov/calendar/internal/web"
)

const pocketCookie = "pocket_flow"

func pocketIdentity(ids []domain.Identity) *domain.Identity {
	for i := range ids {
		if ids[i].Provider == domain.ProviderPocket {
			return &ids[i]
		}
	}
	return nil
}

// Discover only on demand so a provider outage cannot block local sign-in.
func (a *Pages) pocketProvider(ctx context.Context) (*oidc.Provider, oauth2.Config, error) {
	c := a.cfg.Pocket
	p, err := oidc.NewProvider(ctx, c.Issuer)
	if err != nil {
		return nil, oauth2.Config{}, err
	}
	return p, oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Endpoint: p.Endpoint(), RedirectURL: c.RedirectURI, Scopes: []string{"openid", "profile", "email"}}, nil
}

func (a *Pages) pocketStart(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.Pocket.Enabled() {
		a.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	f, ok := a.site.ParseForm(w, r)
	if !ok {
		return
	}
	st := oauthState{Intent: f.Get("intent"), State: crypto.RandomToken(32), Nonce: crypto.RandomToken(32), Verifier: oauth2.GenerateVerifier(), Timezone: f.Get("timezone"), Next: web.SafeNext(f.Get("next")), Expires: a.clock.Now().Add(oauthTTL).Unix()}
	p := auth.PrincipalFrom(r.Context())
	switch st.Intent {
	case intentLogin:
	case intentLink, intentReauth:
		if !p.IsSession() || (st.Intent == intentLink && !p.Fresh(a.clock.Now())) {
			a.site.Fail(w, r, domain.ErrUnauthorized)
			return
		}
		st.Session = p.SessionID
	default:
		a.site.Fail(w, r, domain.ErrInvalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	_, cfg, err := a.pocketProvider(ctx)
	if err != nil {
		a.back(w, r, st, "error", "Pocket ID is unavailable. Try again later.")
		return
	}
	if err := a.site.SetSealed(w, pocketCookie, st, oauthTTL); err != nil {
		a.site.Fail(w, r, err)
		return
	}
	http.Redirect(w, r, cfg.AuthCodeURL(st.State, oauth2.S256ChallengeOption(st.Verifier), oidc.Nonce(st.Nonce)), http.StatusSeeOther)
}

func (a *Pages) pocketCallback(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.Pocket.Enabled() {
		a.site.Fail(w, r, domain.ErrNotFound)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	var st oauthState
	q := r.URL.Query()
	if !a.site.TakeSealed(w, r, pocketCookie, &st) || st.State == "" || a.clock.Now().Unix() > st.Expires || !crypto.Equal([]byte(st.State), []byte(q.Get("state"))) {
		a.back(w, r, oauthState{}, "error", "This Pocket ID sign-in expired. Please try again.")
		return
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		a.back(w, r, st, "info", "Pocket ID sign-in cancelled.")
		return
	}
	p := auth.PrincipalFrom(r.Context())
	if st.Intent != intentLogin && (!p.IsSession() || p.SessionID != st.Session || (st.Intent == intentLink && !p.Fresh(a.clock.Now()))) {
		a.back(w, r, oauthState{}, "error", "Your session changed. Please try again.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	fail := func() { a.back(w, r, st, "error", "Pocket ID sign-in failed. Please try again.") }
	provider, cfg, err := a.pocketProvider(ctx)
	if err != nil {
		fail()
		return
	}
	tok, err := cfg.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(st.Verifier))
	if err != nil {
		fail()
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}).Verify(ctx, raw)
	if err != nil || id.Subject == "" || id.Nonce != st.Nonce {
		fail()
		return
	}
	var claims struct {
		Email, Name string
		Verified    bool `json:"email_verified"`
	}
	if id.Claims(&claims) != nil || !claims.Verified || claims.Email == "" {
		fail()
		return
	}
	x := auth.External{Provider: domain.ProviderPocket, Subject: id.Subject, Email: claims.Email, Name: claims.Name, EmailVerified: claims.Verified, Timezone: st.Timezone}
	switch st.Intent {
	case intentLogin:
		iss, err := a.auth.ExternalLogin(ctx, x, auth.MetaFrom(r))
		if err != nil {
			a.refuse(w, r, st, err)
			return
		}
		a.startSession(w, r, iss)
	case intentReauth:
		if err := a.auth.ExternalReauth(ctx, p, x, auth.MetaFrom(r)); err != nil {
			a.refuse(w, r, st, err)
			return
		}
	case intentLink:
		if err := a.auth.LinkIdentity(ctx, p.UserID, x, auth.MetaFrom(r)); err != nil {
			a.refuse(w, r, st, err)
			return
		}
		a.site.Flash(w, r, "ok", "Pocket ID linked.")
		st.Next = securityPath
	default:
		fail()
		return
	}
	a.site.Redirect(w, r, st.Next)
}

func (a *Pages) unlinkPocket(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := a.auth.UnlinkIdentity(ctx, auth.PrincipalFrom(ctx).UserID, domain.ProviderPocket, auth.MetaFrom(r)); err != nil {
		a.refuse(w, r, oauthState{Intent: intentLink}, err)
		return
	}
	a.site.Flash(w, r, "ok", "Pocket ID unlinked.")
	a.site.Redirect(w, r, securityPath)
}
