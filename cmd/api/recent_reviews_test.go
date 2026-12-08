package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestParseReviewDate(t *testing.T) {
	cases := map[string]time.Time{
		"Aug 19th, 2025": time.Date(2025, 8, 19, 0, 0, 0, 0, time.UTC),
		"Sep 1st, 2020":  time.Date(2020, 9, 1, 0, 0, 0, 0, time.UTC),
		"Dec 22nd, 2024": time.Date(2024, 12, 22, 0, 0, 0, 0, time.UTC),
		"garbage":        {},
	}
	for in, want := range cases {
		if got := parseReviewDate(in); !got.Equal(want) {
			t.Errorf("parseReviewDate(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestGetRecentReviewsSortedAndLimited(t *testing.T) {
	// Review data paths are relative to the repository root.
	wd, _ := os.Getwd()
	if err := os.Chdir("../.."); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	app := &application{}
	req := httptest.NewRequest(http.MethodGet, "/v1/rest/reviews/recent?limit=20", nil)
	rec := httptest.NewRecorder()
	app.getRecentReviews(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	// Decode into a plain struct: RecentReview embeds model.Review, whose
	// UnmarshalJSON is promoted and would drop the instructor fields.
	var reviews []struct {
		Date           string `json:"date"`
		InstructorName string `json:"instructor_name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reviews); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(reviews) != 20 {
		t.Fatalf("got %d reviews, want 20", len(reviews))
	}
	for i := 1; i < len(reviews); i++ {
		if parseReviewDate(reviews[i].Date).After(parseReviewDate(reviews[i-1].Date)) {
			t.Fatalf("not newest first at %d: %s after %s", i, reviews[i].Date, reviews[i-1].Date)
		}
		if reviews[i].InstructorName == "" {
			t.Fatalf("review %d has no instructor name", i)
		}
	}
}

func TestGetRecentReviewsRejectsBadLimit(t *testing.T) {
	app := &application{}
	for _, q := range []string{"0", "-1", "abc"} {
		rec := httptest.NewRecorder()
		app.getRecentReviews(rec, httptest.NewRequest(http.MethodGet, "/v1/rest/reviews/recent?limit="+q, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("limit=%s: status = %d, want 400", q, rec.Code)
		}
	}
}
