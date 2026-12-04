// Package middleware carries the signed-in user, as the accounts module's session check (accountshttp.Protect) found
// them, to kipitrek's handlers.
package middleware

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

type ctxKey struct{}

// WithUser serves next with the user user finds for the request, if any: the routes behind the session check always
// have one, the public ones when the visitor is signed in.
func WithUser(user func(*http.Request) (domain.User, bool), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := user(r); ok {
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, &u))
		}
		next.ServeHTTP(w, r)
	})
}

// UserFrom returns the signed-in user, nil for a visitor.
func UserFrom(ctx context.Context) *domain.User {
	u, _ := ctx.Value(ctxKey{}).(*domain.User)
	return u
}

// ViewerID returns the signed-in user's id, or uuid.Nil for a visitor.
func ViewerID(ctx context.Context) uuid.UUID {
	if u := UserFrom(ctx); u != nil {
		id, _ := uuid.Parse(u.ID) // kipitrek's ids are uuids (accounts.Options.NewID)
		return id
	}
	return uuid.Nil
}
