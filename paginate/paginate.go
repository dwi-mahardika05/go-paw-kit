// Package paginate reads ?page= and ?per_page= with sane bounds.
package paginate

import (
	"net/http"
	"strconv"
)

const (
	DefaultPerPage = 20
	MaxPerPage     = 100
	maxPage        = 1_000_000
)

type Page struct{ Number, PerPage int }

func FromRequest(r *http.Request) Page {
	q := r.URL.Query()
	n, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("per_page"))
	if size <= 0 {
		size = DefaultPerPage
	}
	return Page{Number: max(1, min(n, maxPage)), PerPage: min(size, MaxPerPage)}
}

func (p Page) Limit() int  { return p.PerPage }
func (p Page) Offset() int { return (p.Number - 1) * p.PerPage }
