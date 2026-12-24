package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

//go:embed page.html
var pageText string

var page = template.Must(template.New("page").Parse(pageText))

func routes(apps *identity.Apps, person uuid.UUID) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /app-sign-in", func(w http.ResponseWriter, r *http.Request) { showPage(w, r.URL.Query()) })
	mux.HandleFunc("POST /auth/app/authorize", func(w http.ResponseWriter, r *http.Request) { authorize(w, r, apps, person) })
	mux.HandleFunc("POST /auth/app/token", func(w http.ResponseWriter, r *http.Request) { token(w, r, apps) })
	mux.HandleFunc("GET /me", func(w http.ResponseWriter, r *http.Request) {
		access, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if _, err := apps.User(r.Context(), access); err != nil {
			refuse(w, err)
			return
		}
		answer(w, map[string]string{"name": "Test Person"})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		mux.ServeHTTP(w, r)
	})
}

func appRequest(form url.Values) identity.AppRequest {
	return identity.AppRequest{RedirectURI: form.Get("redirect_uri"), Challenge: form.Get("code_challenge"), Device: form.Get("device")}
}

func showPage(w http.ResponseWriter, form url.Values) {
	request := appRequest(form)
	if err := request.Check(); err != nil || form.Get("code_challenge_method") != "S256" || form.Get("state") == "" {
		http.Error(w, "This link is not from the app.", http.StatusBadRequest)
		return
	}
	// Browsers apply form-action also to where the answer to a form leads, so the way back must be listed.
	back := strings.TrimSuffix(request.RedirectURI, "/")
	if strings.HasPrefix(back, "taskpro:") {
		back = "taskpro:"
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self' "+back+"; frame-ancestors 'none'; base-uri 'none'")
	if err := page.Execute(w, struct {
		identity.AppRequest
		State string
	}{request, form.Get("state")}); err != nil {
		log.Print(err)
	}
}

func authorize(w http.ResponseWriter, r *http.Request, apps *identity.Apps, person uuid.UUID) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "This form cannot be read.", http.StatusBadRequest)
		return
	}
	request, answer := appRequest(r.PostForm), url.Values{"state": {r.PostForm.Get("state")}}
	if err := request.Check(); err != nil {
		http.Error(w, "This link is not from the app.", http.StatusBadRequest)
		return
	}
	if r.PostForm.Get("answer") == "allow" && r.PostForm.Get("email") == "test@example.com" {
		code, err := apps.Allow(r.Context(), person, false, request)
		if err != nil {
			refuse(w, err)
			return
		}
		answer.Set("code", code)
	} else {
		answer.Set("error", "access_denied")
	}
	http.Redirect(w, r, request.RedirectURI+"?"+answer.Encode(), http.StatusSeeOther)
}

func token(w http.ResponseWriter, r *http.Request, apps *identity.Apps) {
	var in struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"code_verifier"`
		RedirectURI  string `json:"redirect_uri"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "This is not JSON.", http.StatusBadRequest)
		return
	}
	var tokens identity.Tokens
	var err error
	if in.RefreshToken != "" {
		tokens, err = apps.Renew(r.Context(), in.RefreshToken)
	} else {
		tokens, err = apps.Exchange(r.Context(), in.Code, in.CodeVerifier, in.RedirectURI)
	}
	if err != nil {
		refuse(w, err)
		return
	}
	answer(w, map[string]any{"access_token": tokens.Access, "refresh_token": tokens.Refresh, "expires_in": int(tokens.ExpiresIn.Seconds())})
}

func answer(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Print(err)
	}
}

func refuse(w http.ResponseWriter, err error) {
	if errors.Is(err, identity.ErrRefused) {
		http.Error(w, "Sign in again.", http.StatusUnauthorized)
		return
	}
	log.Print(err)
	http.Error(w, "The server has a fault.", http.StatusInternalServerError)
}
