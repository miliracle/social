package feed_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/miliracle/my-social/internal/feed"
	"github.com/miliracle/my-social/internal/platform/testdb"
	"github.com/miliracle/my-social/internal/posts"
	"github.com/miliracle/my-social/internal/users"
)

// client talks to an HTTP test server backed by PostgreSQL.
type client struct {
	t   *testing.T
	url string
}

func newClient(t *testing.T) *client {
	t.Helper()

	db := testdb.New(t)
	u, p, f := users.New(db), posts.New(db), feed.New(db)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /users", u.Create)
	mux.HandleFunc("POST /posts", u.Auth(p.Create))
	mux.HandleFunc("POST /users/{handle}/follow", u.Auth(u.Follow))
	mux.HandleFunc("GET /feed", u.Auth(f.List))

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return &client{t: t, url: srv.URL}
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
}
