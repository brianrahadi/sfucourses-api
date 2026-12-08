package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/brianrahadi/sfucourses-api/internal/model"
)

const (
	defaultRecentReviewsLimit = 50
	maxRecentReviewsLimit     = 500
	// Only the newest reviews are kept in memory; requests can't ask for more.
	recentReviewsKept = maxRecentReviewsLimit
)

// RecentReview is a review together with the instructor it was written for.
// It is only encoded: model.Review's UnmarshalJSON is promoted through the
// embedding, so decoding into this type would drop the instructor fields.
type RecentReview struct {
	model.Review
	InstructorName string `json:"instructor_name" example:"Angela Lin" description:"Instructor the review is for"`
	Department     string `json:"department" example:"Accounting department" description:"Instructor's department"`
}

var ordinalSuffix = regexp.MustCompile(`(\d+)(st|nd|rd|th)`)

// parseReviewDate parses dates like "Aug 19th, 2025". Unparseable dates
// become the zero time so they sort last.
func parseReviewDate(s string) time.Time {
	t, err := time.Parse("Jan 2, 2006", ordinalSuffix.ReplaceAllString(s, "$1"))
	if err != nil {
		return time.Time{}
	}
	return t
}

type cachedRecentReviews struct {
	mu      sync.Mutex
	reviews []RecentReview
	builtAt time.Time
}

var recentReviews = &cachedRecentReviews{}

// get returns the newest reviews across all instructors, newest first.
// The scan reads every instructor file, so it is cached like the file index.
func (c *cachedRecentReviews) get() ([]RecentReview, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reviews != nil && time.Since(c.builtAt) < reviewIndexTTL {
		return c.reviews, nil
	}
	reviews, err := buildRecentReviews()
	if err != nil {
		if c.reviews != nil {
			return c.reviews, nil
		}
		return nil, err
	}
	c.reviews = reviews
	c.builtAt = time.Now()
	return reviews, nil
}

func buildRecentReviews() ([]RecentReview, error) {
	index, err := instructorReviewFiles.get()
	if err != nil {
		return nil, err
	}

	type dated struct {
		RecentReview
		at time.Time
	}
	var all []dated
	for _, files := range index.byName {
		for _, f := range files {
			data, err := os.ReadFile(f.path)
			if err != nil {
				continue
			}
			var inst model.InstructorReviewData
			if err := json.Unmarshal(data, &inst); err != nil {
				continue
			}
			for _, r := range inst.Reviews {
				all = append(all, dated{
					RecentReview: RecentReview{Review: r, InstructorName: inst.ProfessorName, Department: inst.Department},
					at:           parseReviewDate(r.Date),
				})
			}
		}
	}

	// Dates are day-precision, so break ties deterministically.
	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].at.Equal(all[j].at) {
			return all[i].at.After(all[j].at)
		}
		if all[i].InstructorName != all[j].InstructorName {
			return all[i].InstructorName < all[j].InstructorName
		}
		if all[i].CourseCode != all[j].CourseCode {
			return all[i].CourseCode < all[j].CourseCode
		}
		return all[i].ReviewMsg < all[j].ReviewMsg
	})

	if len(all) > recentReviewsKept {
		all = all[:recentReviewsKept]
	}
	out := make([]RecentReview, len(all))
	for i, d := range all {
		out[i] = d.RecentReview
	}
	return out, nil
}

// @Summary		Get recent reviews
// @Description	Returns the newest reviews across all instructors, newest first
// @Tags			Reviews
// @Accept			json
// @Produce		json
// @Param			limit	query		int				false	"Number of reviews (default 50, max 500)"
// @Success		200		{array}		RecentReview	"Recent reviews"
// @Failure		400		{object}	ErrorResponse	"Invalid limit"
// @Failure		500		{object}	ErrorResponse	"Internal server error"
// @Router			/v1/rest/reviews/recent [get]
func (app *application) getRecentReviews(w http.ResponseWriter, r *http.Request) {
	limit := defaultRecentReviewsLimit
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			app.badRequestResponse(w, r, errors.New("limit must be a positive integer"))
			return
		}
		limit = min(n, maxRecentReviewsLimit)
	}

	reviews, err := recentReviews.get()
	if err != nil {
		app.internalServerError(w, r, err)
		return
	}
	if len(reviews) > limit {
		reviews = reviews[:limit]
	}

	if err := writeJSON(w, http.StatusOK, reviews); err != nil {
		app.internalServerError(w, r, err)
	}
}
