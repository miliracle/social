package users

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/miliracle/my-social/internal/platform/httpx"
)

// target finds the user named in the path, or writes an error response.
func (h *Handler) target(w http.ResponseWriter, r *http.Request) (int64, bool) {
	var id int64
	err := h.db.QueryRow(r.Context(),
		`select id from users where handle = $1`, r.PathValue("handle")).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "no such user")
		return 0, false
	}
	if err != nil {
		httpx.ServerError(w, r, err)
		return 0, false
	}

	return id, true
}

// Follow makes the authenticated user follow the user named in the path.
func (h *Handler) Follow(w http.ResponseWriter, r *http.Request) {
	followee, ok := h.target(w, r)
	if !ok {
		return
	}

	follower := ID(r.Context())
	if follower == followee {
		httpx.Error(w, http.StatusBadRequest, "cannot follow yourself")
		return
	}

	_, err := h.db.Exec(r.Context(),
		`insert into follows (follower_id, followee_id) values ($1, $2) on conflict do nothing`,
		follower, followee)
	if err != nil {
		httpx.ServerError(w, r, err)
		return
	}
	// Who they follow just changed, so their timeline is out of date. Forget it; the next read builds it again.
	if err := h.tl.Drop(r.Context(), follower); err != nil {
		httpx.ServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Unfollow makes the authenticated user stop following the user named in the path.
func (h *Handler) Unfollow(w http.ResponseWriter, r *http.Request) {
	followee, ok := h.target(w, r)
	if !ok {
		return
	}

	_, err := h.db.Exec(r.Context(),
		`delete from follows where follower_id = $1 and followee_id = $2`,
		ID(r.Context()), followee)
	if err != nil {
		httpx.ServerError(w, r, err)
		return
	}
	// Who they follow just changed, so their timeline is out of date. Forget it; the next read builds it again.
	if err := h.tl.Drop(r.Context(), ID(r.Context())); err != nil {
		httpx.ServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
