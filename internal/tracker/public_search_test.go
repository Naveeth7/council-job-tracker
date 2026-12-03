package tracker

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWorkdayUnavailableDetailKeepsPartialCoverage(t *testing.T) {
	s := NewScanner()
	s.Delay = 0
	s.Client = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		body := "User-agent: *\nAllow: /"
		status := 200
		if r.URL.Path != "/robots.txt" {
			if strings.HasSuffix(r.URL.Path, "/jobs") {
				if r.Method != "POST" {
					t.Fatal("expected read-only JSON search")
				}
				body = `{"total":2,"jobPostings":[{"externalPath":"/job/A/one"},{"externalPath":"/job/B/two"}]}`
			} else if strings.HasSuffix(r.URL.Path, "/two") {
				status = 404
				body = "Unavailable"
			} else {
				body = `{"jobPostingInfo":{"title":"ICT Analyst","jobDescription":"Full technical responsibilities","externalUrl":"https://hull.wd103.myworkdayjobs.com/HCC/job/A/one","startDate":"2026-12-01","endDate":"2026-12-20"}}`
			}
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})}
	jobs, ch := s.ScanCouncil(context.Background(), Council{Name: "Hull City Council", URL: "https://hull.wd103.myworkdayjobs.com/en-GB/HCC", Adapter: "workday", Confirmed: true})
	if ch.Status != "partial" || len(jobs) != 1 || jobs[0].Deadline != "2026-12-20" {
		t.Fatalf("%+v %+v", ch, jobs)
	}
}
func TestJSONSearchDoesNotRetryAccessDenial(t *testing.T) {
	s := NewScanner()
	s.Delay = 0
	calls := 0
	s.Client = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		status := 403
		body := "Denied"
		if r.URL.Path == "/robots.txt" {
			status = 200
			body = "User-agent: *\nAllow: /"
		} else {
			calls++
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})}
	if _, e := s.searchJSON(context.Background(), "https://example.org/search", map[string]any{}); e == nil || calls != 1 {
		t.Fatalf("%v calls=%d", e, calls)
	}
}
func TestModernJGPReadsAdvertWithoutHeroText(t *testing.T) {
	n, _ := parseHTML(strings.NewReader(`<h1>Council careers</h1><div class="vacancy-title"><h1>ICT Analyst</h1></div><ul class="vacancy-properties"><li><strong>Closing Date:</strong> 20/12/2026 at 23:59</li></ul><div class="vacancy-view-section">Full digital responsibilities</div><div class="vacancy-view-section">How to apply: Sign in</div>`))
	j := jgpDetail(n, "https://example.org/vacancies/123", "Council")
	if len(j) != 1 || j[0].Title != "ICT Analyst" || j[0].Deadline != "2026-12-20" || strings.Contains(j[0].Description, "Sign in") {
		t.Fatalf("%+v", j)
	}
}
func TestSAPPathPaginationSelectsNextPage(t *testing.T) {
	n, _ := parseHTML(strings.NewReader(`<a href="/go/all/100/" title="Page 1" aria-current="page">1</a><a href="/go/all/100/25/" title="Page 2">2</a><a href="/go/all/100/50/" title="Page 3">3</a>`))
	ls := expandedLinks(n, "https://example.org/go/all/100/", "sap")
	if ls.next != "https://example.org/go/all/100/25/" {
		t.Fatalf("%+v", ls)
	}
}
