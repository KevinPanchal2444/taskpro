package http

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

// Somebody who has entered only the password is signed in nowhere. The first three are all that they can do.
func (s *Server) secondStepEndpoints() {
	account(s, "POST", "/api/v1/auth/totp", access.Public, s.enterCode)
	account(s, "POST", "/api/v1/auth/totp/set-up", access.Public, s.beginAtSignIn)
	account(s, "DELETE", "/api/v1/auth/totp", access.Public, s.giveUpSignIn)
	account(s, "GET", "/api/v1/me/totp", access.Self, s.secondStep)
	account(s, "POST", "/api/v1/me/totp", access.Self, s.beginSecondStep)
	account(s, "POST", "/api/v1/me/totp/activate", access.Self, s.activateSecondStep)
	account(s, "DELETE", "/api/v1/me/totp", access.Self, s.removeSecondStep)
	account(s, "POST", "/api/v1/me/recovery-codes", access.Self, s.newRecoveryCodes)
}

type codeRequest struct {
	Body struct {
		Code string `json:"code" maxLength:"100" doc:"Spaces and hyphens do not count"`
	}
}

type codeEntered struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		RecoveryCodes []string `json:"recovery_codes" doc:"Only if this code has finished the set-up. They are never shown again"`
	}
}

func (s *Server) enterCode(ctx context.Context, in *codeRequest) (*codeEntered, error) {
	client, _ := s.from(ctx)
	token, codes, err := s.Accounts.EnterCode(ctx, client, in.Body.Code)
	if err != nil {
		return nil, over(err)
	}
	out := codeEntered{SetCookie: sessionCookie(token)}
	out.Body.RecoveryCodes = codes
	return &out, nil
}

// over tells somebody whose sign-in has ended to begin again. Nobody was signed in, so "not signed in" would say nothing.
func over(err error) error {
	if errors.Is(err, identity.ErrRefused) {
		return Fault{Code: ValidationFailed, Fields: []FieldFault{{"code", "again", "This sign-in took too long or has ended. Please begin again with your password"}}}
	}
	return err
}

func (s *Server) giveUpSignIn(ctx context.Context, _ *struct{}) (*struct{}, error) {
	client, _ := s.from(ctx)
	return nil, s.Accounts.GiveUp(ctx, client)
}

type totpSecret struct {
	Body struct {
		Secret  string `json:"secret" doc:"To type into the app, if it cannot read the picture"`
		Address string `json:"address" doc:"Begins with otpauth:// and opens an app on the same device"`
		QR      string `json:"qr" doc:"The address as a path of SVG: dark squares of 1 × 1"`
		Size    int    `json:"qr_size" doc:"Width and height of the picture, without the free space around it"`
	}
}

func secretFor(secret identity.Secret, err error) (*totpSecret, error) {
	if err != nil {
		return nil, err
	}
	var out totpSecret
	out.Body.Secret, out.Body.Address, out.Body.QR, out.Body.Size = secret.Text, secret.Address, secret.QR, secret.Size
	return &out, nil
}

func (s *Server) beginAtSignIn(ctx context.Context, _ *struct{}) (*totpSecret, error) {
	client, _ := s.from(ctx)
	secret, err := s.Accounts.BeginAtSignIn(ctx, client)
	return secretFor(secret, over(err))
}

func (s *Server) beginSecondStep(ctx context.Context, _ *struct{}) (*totpSecret, error) {
	_, session := s.from(ctx)
	return secretFor(s.Accounts.BeginSecondStep(ctx, session))
}

type secondStep struct {
	Body struct {
		On        *time.Time `json:"on_since" doc:"null: the second step is off"`
		CodesLeft int64      `json:"recovery_codes_left"`
		Required  bool       `json:"required" doc:"True: the installation demands it from everybody who signs in with a password"`
	}
}

func (s *Server) secondStep(ctx context.Context, _ *struct{}) (*secondStep, error) {
	_, session := s.from(ctx)
	step, err := s.Accounts.SecondStepOf(ctx, session.UserID)
	if err != nil {
		return nil, err
	}
	var out secondStep
	out.Body.CodesLeft, out.Body.Required = step.CodesLeft, step.Required
	if step.ActivatedAt != nil {
		since := step.ActivatedAt.UTC()
		out.Body.On = &since
	}
	return &out, nil
}

type codeList struct {
	Body struct {
		RecoveryCodes []string `json:"recovery_codes" doc:"Each works once. They are never shown again"`
	}
}

func codesShown(codes []string, err error) (*codeList, error) {
	if err != nil {
		return nil, err
	}
	var out codeList
	out.Body.RecoveryCodes = codes
	return &out, nil
}

func (s *Server) activateSecondStep(ctx context.Context, in *codeRequest) (*codeList, error) {
	client, session := s.from(ctx)
	return codesShown(s.Accounts.ActivateSecondStep(ctx, client, session, in.Body.Code))
}

func (s *Server) removeSecondStep(ctx context.Context, _ *struct{}) (*struct{}, error) {
	client, session := s.from(ctx)
	return nil, s.Accounts.RemoveSecondStep(ctx, client, session)
}

func (s *Server) newRecoveryCodes(ctx context.Context, _ *struct{}) (*codeList, error) {
	client, session := s.from(ctx)
	return codesShown(s.Accounts.NewRecoveryCodes(ctx, client, session))
}
