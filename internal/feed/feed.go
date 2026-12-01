package feed

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/miliracle/my-social/internal/platform/httpx"
	"github.com/miliracle/my-social/internal/timeline"
	"github.com/miliracle/my-social/internal/users"
)

// Post is a post as shown in a feed, with its author's handle.
type Post struct {
	ID        int64     `json:"id"`
	Handle    string    `json:"handle"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type Page struct {
	Posts      []Post `json:"posts"`
	NextCursor *int64 `json:"next_cursor"`
	HasNext    bool   `json:"has_next"`
}

type Handler struct {
	db *pgxpool.Pool
	tl *timeline.Store
}

func New(db *pgxpool.Pool, tl *timeline.Store) *Handler {
	return &Handler{db: db, tl: tl}
}

// List returns a page of the caller's home feed, newest first.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 {
		limit = 20
	}
	limit = min(limit, 100)
	cursor := int64(math.MaxInt64)

	if s := q.Get("cursor"); s != "" {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id < 1 {
			httpx.Error(w, http.StatusBadRequest, "cursor must be a post id")
			return
		}
		cursor = id
	}

	ctx := r.Context()
	ids, err := h.tl.Page(ctx, users.ID(ctx), cursor, limit+1)
	if err != nil {
		httpx.ServerError(w, r, err)
		return
	}
	rows, err := h.db.Query(ctx, `
		select p.id, u.handle, p.body, p.created_at
		from posts p
		join users u on u.id = p.user_id
		where p.id = any($1)
		order by p.id desc`, ids)
	if err != nil {
		httpx.ServerError(w, r, err)
		return
	}

	posts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Post])
	if err != nil {
		httpx.ServerError(w, r, err)
		return
	}
	page := Page{Posts: posts}
	if len(posts) > limit {
		page.Posts = posts[:limit]
		page.NextCursor = &posts[limit-1].ID
		page.HasNext = true
	}
	httpx.JSON(w, http.StatusOK, page)
}
