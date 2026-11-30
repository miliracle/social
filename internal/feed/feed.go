package feed

import (
	"math"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/miliracle/my-social/internal/platform/httpx"
	"github.com/miliracle/my-social/internal/posts"
	"github.com/miliracle/my-social/internal/users"
)

type Page struct {
	Posts      []posts.Post `json:"posts"`
	NextCursor *int64       `json:"next_cursor"`
	HasNext    bool         `json:"has_next"`
}

type Handler struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Handler {
	return &Handler{db: db}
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
	rows, err := h.db.Query(ctx, `
		select p.id, p.user_id, p.body, p.created_at
		from follows f
		cross join lateral (
			select id, user_id, body, created_at
			from posts
			where user_id = f.followee_id and id < $2
			order by id desc
			limit $3
		) p
		where f.follower_id = $1
		order by p.id desc
		limit $3`, users.ID(ctx), cursor, limit+1)
	if err != nil {
		httpx.ServerError(w, r, err)
		return
	}

	posts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[posts.Post])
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
