package auth

import (
	"context"
	"errors"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// Handler implements the auth operations of the OpenAPI spec. It translates
// between generated API types and the service; it holds no business rules.
type Handler struct {
	svc          *Service
	cookieSecure bool
}

// NewHandler returns the auth handler.
func NewHandler(svc *Service, cookieSecure bool) *Handler {
	return &Handler{svc: svc, cookieSecure: cookieSecure}
}

// RegisterUser creates an account and logs it in.
func (h *Handler) RegisterUser(ctx context.Context, req apigen.RegisterUserRequestObject) (apigen.RegisterUserResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.ErrValidation
	}
	s, err := h.svc.Register(ctx, string(req.Body.Email), req.Body.Password)
	if err != nil {
		return nil, err
	}
	cookie := refreshCookie(s.RefreshToken, s.RefreshTTL, h.cookieSecure)
	return apigen.RegisterUser201JSONResponse{
		Body:    toAPISession(s),
		Headers: apigen.RegisterUser201ResponseHeaders{SetCookie: &cookie},
	}, nil
}

// LoginUser checks credentials and starts a session.
func (h *Handler) LoginUser(ctx context.Context, req apigen.LoginUserRequestObject) (apigen.LoginUserResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.ErrValidation
	}
	s, err := h.svc.Login(ctx, req.Body.Email, req.Body.Password)
	if err != nil {
		return nil, err
	}
	cookie := refreshCookie(s.RefreshToken, s.RefreshTTL, h.cookieSecure)
	return apigen.LoginUser200JSONResponse{
		Body:    toAPISession(s),
		Headers: apigen.LoginUser200ResponseHeaders{SetCookie: &cookie},
	}, nil
}

// RefreshSession rotates the refresh cookie and returns a new access token.
// When the session has ended, the error response also clears the cookie, so
// the browser stops sending a dead token.
func (h *Handler) RefreshSession(ctx context.Context, req apigen.RefreshSessionRequestObject) (apigen.RefreshSessionResponseObject, error) {
	s, err := h.svc.Refresh(ctx, cookieValue(req.Params.TrRefresh))
	if err != nil {
		if errors.Is(err, ErrSessionEnded) || errors.Is(err, ErrAccountDisabled) {
			return nil, sessionEndedError{err: err, clearCookie: clearedRefreshCookie(h.cookieSecure)}
		}
		return nil, err
	}
	cookie := refreshCookie(s.RefreshToken, s.RefreshTTL, h.cookieSecure)
	return apigen.RefreshSession200JSONResponse{
		Body:    toAPISession(s),
		Headers: apigen.RefreshSession200ResponseHeaders{SetCookie: &cookie},
	}, nil
}

// LogoutSession revokes the login and clears the cookie. It always succeeds.
func (h *Handler) LogoutSession(ctx context.Context, req apigen.LogoutSessionRequestObject) (apigen.LogoutSessionResponseObject, error) {
	if err := h.svc.Logout(ctx, cookieValue(req.Params.TrRefresh)); err != nil {
		return nil, err
	}
	cookie := clearedRefreshCookie(h.cookieSecure)
	return apigen.LogoutSession204Response{
		Headers: apigen.LogoutSession204ResponseHeaders{SetCookie: &cookie},
	}, nil
}

// GetMe returns the logged-in user.
func (h *Handler) GetMe(ctx context.Context, _ apigen.GetMeRequestObject) (apigen.GetMeResponseObject, error) {
	u, err := h.svc.Me(ctx)
	if err != nil {
		return nil, err
	}
	return apigen.GetMe200JSONResponse(toAPIUser(u)), nil
}

// sessionEndedError carries a Set-Cookie value that the error writer adds to
// the response (see SetCookieOnError), so a failed refresh also deletes the
// cookie in the browser.
type sessionEndedError struct {
	err         error
	clearCookie string
}

func (e sessionEndedError) Error() string { return e.err.Error() }
func (e sessionEndedError) Unwrap() error { return e.err }

// SetCookieOnError returns the Set-Cookie value an error asks for, if any.
// The HTTP error handler calls it before writing the error response.
func SetCookieOnError(err error) (string, bool) {
	var e sessionEndedError
	if errors.As(err, &e) {
		return e.clearCookie, true
	}
	return "", false
}

func cookieValue(c *apigen.RefreshCookie) string {
	if c == nil {
		return ""
	}
	return *c
}

func toAPISession(s Session) apigen.Session {
	return apigen.Session{
		AccessToken: s.AccessToken,
		TokenType:   apigen.Bearer,
		ExpiresIn:   int(s.ExpiresIn.Seconds()),
		User:        toAPIUser(s.User),
	}
}

func toAPIUser(u User) apigen.User {
	return apigen.User{
		Id:        u.ID,
		Email:     u.Email,
		Role:      apigen.UserRole(u.Role),
		CreatedAt: u.CreatedAt,
	}
}
