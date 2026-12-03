package tracker

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestEployPagerUsesOnlyHiddenStateAndNextEvent(t *testing.T) {
	n, _ := parseHTML(strings.NewReader(`<input type="hidden" name="__VIEWSTATE" value="state"><input name="password" value="secret"><a href="javascript:__doPostBack('ctl00$VacancyPager','2')">Next</a>`))
	q := eployNext(n)
	if q.Get("__VIEWSTATE") != "state" || q.Get("__EVENTARGUMENT") != "2" || q.Get("password") != "" {
		t.Fatalf("unexpected pager: %v", q)
	}
	n, _ = parseHTML(strings.NewReader(`<a href="javascript:__doPostBack('Login','')">Next</a>`))
	if eployNext(n) != nil {
		t.Fatal("login action treated as search paging")
	}
}
func TestEployCollectsEveryPageAndPreservesDates(t *testing.T) {
	s := NewScanner()
	s.Delay = 0
	s.Client = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		body := "User-agent: *\nAllow: /"
		if r.URL.Path != "/robots.txt" {
			switch r.URL.Path {
			case "/vacancies/vacancy-search-results.aspx":
				if r.Method == "POST" {
					r.ParseForm()
					if r.Form.Get("__EVENTARGUMENT") != "2" {
						t.Fatal("wrong paging event")
					}
					body = `<h1>2 Vacancies</h1><a href="2/second.html">Second</a>`
				} else {
					body = `<h1>2 Vacancies</h1><a href="1/first.html">First</a><input type="hidden" name="__VIEWSTATE" value="test"><a href="javascript:__doPostBack('ctl00$VacancyPager','2')">Next</a>`
				}
			default:
				body = `<script type="application/ld+json">{"@type":"JobPosting","title":"Digital Analyst","description":"Full ICT responsibilities","datePosted":"2026-12-01","validThrough":"2026-12-15"}</script>`
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})}
	jobs, ch := s.ScanCouncil(context.Background(), Council{Name: "Example", URL: "https://example.org/vacancies/vacancy-search-results.aspx", Adapter: "eploy", Confirmed: true})
	if ch.Status != "checked" || len(jobs) != 2 || jobs[0].Deadline != "2026-12-15" {
		t.Fatalf("%+v %+v", ch, jobs)
	}
}
func TestSemanticAdvertUsesApplicationClosingDate(t *testing.T) {
	n, _ := parseHTML(strings.NewReader(`<span itemprop="title">Systems Officer</span><div itemprop="description">Contract end date: 01/01/2028. Closing Date: 15/12/2026</div>`))
	jobs := semanticJob(n, "https://example.org/job/1", "Council")
	if len(jobs) != 1 || jobs[0].Deadline != "2026-12-15" {
		t.Fatalf("%+v", jobs)
	}
}
func TestModernTribePadDetailsAndPager(t *testing.T) {
	n, _ := parseHTML(strings.NewReader(`<h1>ICT Analyst</h1><div class="job-advert-content">Full technical responsibilities</div><div class="job_details_table"><div class="row"><div>Closing Date:</div><div>15/12/2026</div></div></div>`))
	j := tribePadDetail(n, "https://example.org/members/modules/job/detail.php?record=12", "Council")
	if len(j) != 1 || j[0].Deadline != "2026-12-15" {
		t.Fatalf("%+v", j)
	}
	n, _ = parseHTML(strings.NewReader(`<a href="/members/modules/job/detail.php?record=12">ICT Analyst</a><a href="/v2/job/search?page=2">›</a>`))
	l := links(n, "https://example.org/v2/job/search", "tribepad")
	if len(l.jobs) != 1 || !strings.Contains(l.next, "page=2") {
		t.Fatalf("%+v", l)
	}
}

func TestDottedJGPTemplate(t *testing.T) {
	n, _ := parseHTML(strings.NewReader(`<header class="vacancy.header"><h2>Planning Analyst</h2></header><section class="vacancy.details">Full responsibilities</section><div class="row"><div>Closing Date:</div><div>20/12/2026</div></div>`))
	jobs := jgpDetail(n, "https://example.org/vacancies/1", "Council")
	if len(jobs) != 1 || jobs[0].Deadline != "2026-12-20" {
		t.Fatalf("%+v", jobs)
	}
}
