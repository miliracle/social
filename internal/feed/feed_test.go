package feed_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/miliracle/my-social/internal/feed"
	"github.com/miliracle/my-social/internal/platform/testdb"
	"github.com/miliracle/my-social/internal/posts"
	"github.com/miliracle/my-social/internal/timeline"
	"github.com/miliracle/my-social/internal/users"
	"github.com/redis/go-redis/v9"
)

// client talks to an HTTP test server backed by PostgreSQL and Redis.
type client struct {
	t   *testing.T
	url string
	db  *pgxpool.Pool
	rdb *redis.Client
}

func newClient(t *testing.T) *client {
	t.Helper()

	db, rdb := testdb.New(t), testdb.Redis(t)

	tl := timeline.New(db, rdb)
	u, p, f := users.New(db, tl), posts.New(db, tl), feed.New(db, tl)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /users", u.Create)
	mux.HandleFunc("POST /posts", u.Auth(p.Create))
	mux.HandleFunc("POST /users/{handle}/follow", u.Auth(u.Follow))
	mux.HandleFunc("DELETE /users/{handle}/follow", u.Auth(u.Unfollow))
	mux.HandleFunc("GET /feed", u.Auth(f.List))

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return &client{t: t, url: srv.URL, db: db, rdb: rdb}
}

// call sends a request, checks the response status, and decodes JSON when out is provided.
func (c *client) call(method, path, token, body string, want int, out any) {
	c.t.Helper()

	req, err := http.NewRequest(method, c.url+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()

	if res.StatusCode != want {
		c.t.Fatalf("%s %s returned status %d, want %d", method, path, res.StatusCode, want)
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			c.t.Fatalf("decode response for %s %s: %v", method, path, err)
		}
	}
}

// signUp creates a user and returns their token.
func (c *client) signUp(handle string) string {
	c.t.Helper()

	var out struct {
		Token string `json:"token"`
	}
	c.call(http.MethodPost, "/users", "", fmt.Sprintf(`{"handle": %q}`, handle), http.StatusCreated, &out)
	return out.Token
}

func TestFeedPaging(t *testing.T) {
	c := newClient(t)
	alice, bob, carol := c.signUp("alice"), c.signUp("bob"), c.signUp("carol")

	c.call(http.MethodPost, "/users/alice/follow", carol, "", http.StatusNoContent, nil)
	c.call(http.MethodPost, "/users/bob/follow", carol, "", http.StatusNoContent, nil)
	for i, token := range []string{alice, bob, alice, bob, carol} {
		body := fmt.Sprintf(`{"body": "post %d"}`, i+1)
		c.call(http.MethodPost, "/posts", token, body, http.StatusCreated, nil)
	}

	var got []int64
	var handles []string
	const firstPage = "/feed?limit=2"
	path := firstPage
	for pageNumber := 1; pageNumber <= 2; pageNumber++ {
		var page feed.Page
		c.call(http.MethodGet, path, carol, "", http.StatusOK, &page)
		if len(page.Posts) != 2 {
			t.Fatalf("page %d has %d posts, want 2", pageNumber, len(page.Posts))
		}
		for _, post := range page.Posts {
			got = append(got, post.ID)
			handles = append(handles, post.Handle)
		}

		if pageNumber == 1 {
			if !page.HasNext || page.NextCursor == nil || *page.NextCursor != page.Posts[1].ID {
				t.Fatalf("first page should have a next cursor matching its last post ID, %d", page.Posts[1].ID)
			}
			path = fmt.Sprintf("%s&cursor=%d", firstPage, *page.NextCursor)
		} else if page.HasNext || page.NextCursor != nil {
			t.Fatal("second page should be the last page with no next cursor")
		}
	}

	if want := []int64{4, 3, 2, 1}; !slices.Equal(got, want) {
		t.Fatalf("feed post IDs = %v, want %v", got, want)
	}
	if want := []string{"bob", "alice", "bob", "alice"}; !slices.Equal(handles, want) {
		t.Fatalf("feed post handles = %v, want %v", handles, want)
	}
}

// follow makes the user with this token follow handle.
func (c *client) follow(token, handle string) {
	c.t.Helper()
	c.call(http.MethodPost, "/users/"+handle+"/follow", token, "", http.StatusNoContent, nil)
}

// unfollow makes the user with this token stop following handle.
func (c *client) unfollow(token, handle string) {
	c.t.Helper()
	c.call(http.MethodDelete, "/users/"+handle+"/follow", token, "", http.StatusNoContent, nil)
}

// post publishes a post as the user with this token.
func (c *client) post(token, body string) {
	c.t.Helper()
	c.call(http.MethodPost, "/posts", token, fmt.Sprintf(`{"body": %q}`, body), http.StatusCreated, nil)
}

// feedIDs fetches one page of the feed and returns its post ids.
func (c *client) feedIDs(token, query string) []int64 {
	c.t.Helper()

	var page feed.Page
	c.call(http.MethodGet, "/feed"+query, token, "", http.StatusOK, &page)
	ids := make([]int64, len(page.Posts))
	for i, post := range page.Posts {
		ids[i] = post.ID
	}
	return ids
}

// walk pages through the whole feed and returns every post id, in the order served.
func (c *client) walk(token string, limit int) []int64 {
	c.t.Helper()

	var got []int64
	path := fmt.Sprintf("/feed?limit=%d", limit)
	for pageNumber := 1; pageNumber <= 100; pageNumber++ {
		var page feed.Page
		c.call(http.MethodGet, path, token, "", http.StatusOK, &page)
		for _, post := range page.Posts {
			got = append(got, post.ID)
		}
		if !page.HasNext {
			return got
		}
		path = fmt.Sprintf("/feed?limit=%d&cursor=%d", limit, *page.NextCursor)
	}
	c.t.Fatal("feed never reached its last page")
	return nil
}

// timeline returns the members of the only timeline in Redis, newest first,
// or nil when Redis has none. The member "0" is the marker, not a post.
func (c *client) timeline() []string {
	c.t.Helper()
	ctx := context.Background()

	keys := c.rdb.Keys(ctx, "timeline:*").Val()
	if len(keys) == 0 {
		return nil
	}
	if len(keys) > 1 {
		c.t.Fatalf("want at most one timeline in redis, got %v", keys)
	}
	return c.rdb.ZRevRange(ctx, keys[0], 0, -1).Val()
}

func assertIDs(t *testing.T, got, want []int64) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("feed post IDs = %v, want %v", got, want)
	}
}

func assertTimeline(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("redis timeline = %v, want %v", got, want)
	}
}

// TestTimelineBuiltOnRead follows a timeline through its life in Redis: missing,
// built by the first read, added to by Push, lost, and built again.
func TestTimelineBuiltOnRead(t *testing.T) {
	c := newClient(t)
	alice, carol := c.signUp("alice"), c.signUp("carol")
	c.follow(carol, "alice")
	c.post(alice, "post 1")
	c.post(alice, "post 2")

	// Carol has no timeline, so Push skips her instead of creating a one-post timeline.
	assertTimeline(t, c.timeline())

	// Her first read builds it from Postgres. "0" is the marker.
	assertIDs(t, c.feedIDs(carol, ""), []int64{2, 1})
	assertTimeline(t, c.timeline(), "2", "1", "0")

	// It exists now, so Push adds to it.
	c.post(alice, "post 3")
	assertTimeline(t, c.timeline(), "3", "2", "1", "0")

	// If Redis loses it, the next read builds it again.
	if err := c.rdb.FlushDB(context.Background()).Err(); err != nil {
		t.Fatal(err)
	}
	assertIDs(t, c.feedIDs(carol, ""), []int64{3, 2, 1})
	assertTimeline(t, c.timeline(), "3", "2", "1", "0")
}

// TestFollowRefreshesFeed gives Carol a full timeline of Bob's older posts.
// Without Drop it would keep serving them and never show Alice's newer posts.
func TestFollowRefreshesFeed(t *testing.T) {
	c := newClient(t)
	alice, bob, carol := c.signUp("alice"), c.signUp("bob"), c.signUp("carol")
	for i := 1; i <= 3; i++ {
		c.post(bob, fmt.Sprintf("post %d", i))
	}
	for i := 4; i <= 5; i++ {
		c.post(alice, fmt.Sprintf("post %d", i))
	}
	c.follow(carol, "bob")
	assertIDs(t, c.feedIDs(carol, "?limit=2"), []int64{3, 2})

	c.follow(carol, "alice")

	assertIDs(t, c.feedIDs(carol, "?limit=2"), []int64{5, 4})
}

// TestUnfollowRefreshesFeed checks that posts from someone Carol unfollowed
// leave her feed at once, not when her timeline expires.
func TestUnfollowRefreshesFeed(t *testing.T) {
	c := newClient(t)
	bob, carol := c.signUp("bob"), c.signUp("carol")
	for i := 1; i <= 3; i++ {
		c.post(bob, fmt.Sprintf("post %d", i))
	}
	c.follow(carol, "bob")
	assertIDs(t, c.feedIDs(carol, "?limit=2"), []int64{3, 2})

	c.unfollow(carol, "bob")

	assertIDs(t, c.feedIDs(carol, "?limit=2"), []int64{})
}

// TestFeedPastTimelineCap pages past the MAX ids Redis keeps, so Postgres must
// serve the rest with nothing lost or repeated, and a new post must trim the
// timeline back to MAX posts without removing the marker.
func TestFeedPastTimelineCap(t *testing.T) {
	c := newClient(t)
	alice, carol := c.signUp("alice"), c.signUp("carol")
	c.follow(carol, "alice")

	// Insert straight into Postgres, since 805 API calls would be slow.
	total := timeline.MAX + 5
	_, err := c.db.Exec(context.Background(), `
		insert into posts (user_id, body)
		select u.id, 'post ' || g from users u, generate_series(1, $2::int) g
		where u.handle = $1`, "alice", total)
	if err != nil {
		t.Fatal(err)
	}
	var want []int64
	for id := total; id >= 1; id-- {
		want = append(want, int64(id))
	}

	if got := c.walk(carol, 100); !slices.Equal(got, want) {
		t.Fatalf("feed returned %d posts, want %d, newest first with none lost or repeated", len(got), len(want))
	}
	if got := c.timeline(); len(got) != timeline.MAX+1 {
		t.Fatalf("timeline has %d members, want %d (MAX posts + marker)", len(got), timeline.MAX+1)
	}

	c.post(alice, "one more")

	got := c.timeline()
	if len(got) != timeline.MAX+1 || got[0] != fmt.Sprint(total+1) || got[len(got)-1] != "0" {
		t.Fatalf("after a new post the timeline has %d members from %s to %s, want %d from %d to the marker",
			len(got), got[0], got[len(got)-1], timeline.MAX+1, total+1)
	}
}
