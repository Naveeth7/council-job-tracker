package tracker

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestEalingReadsAdvertsBeyondVisiblePage(t *testing.T) {
	jobs := []map[string]string{}
	for _, id := range []string{"1", "2"} {
		jobs = append(jobs, map[string]string{"jobPostId": id, "obfuscatedId": "public-site", "jobTitle": "Digital Analyst", "jobDescription": "<p>Maintain ICT applications.</p>", "dateCreated": "2026-12-01T10:00:00Z", "expiryDate": "2026-12-15T23:59:59Z"})
	}
	state := map[string]any{"vacancy-search": map[string]any{"parameters": map[string]string{"siteType": "External", "careersSiteObfuscatedId": "public-site"}, "result": map[string]any{"careersSiteVacancies": jobs}}}
	b, _ := json.Marshal(state)
	s := fixtureScanner(map[string]string{"/vacancies": `<p>1-1 of 2</p><a href="/job/1">First visible job</a><script id="ng-state" type="application/json">` + string(b) + `</script>`})
	out, ch := s.ScanCouncil(context.Background(), Council{Name: "Ealing", URL: "https://example.org/vacancies", Adapter: "ealing", Confirmed: true})
	if ch.Status != "checked" || len(out) != 2 || out[1].Deadline != "2026-12-15" || out[1].Posted != "2026-12-01" || out[1].URL != "https://example.org/job/2" {
		t.Fatalf("%+v %+v", ch, out)
	}
}
func TestEalingCannotClaimMissingStateIsZeroVacancies(t *testing.T) {
	s := fixtureScanner(map[string]string{"/vacancies": `<h1>Vacancies</h1>`})
	out, ch := s.ScanCouncil(context.Background(), Council{Name: "Ealing", URL: "https://example.org/vacancies", Adapter: "ealing", Confirmed: true})
	if ch.Status == "checked" || len(out) != 0 {
		t.Fatal(ch, out)
	}
}
func TestCouncilPagePaginationAndFullAdvert(t *testing.T) {
	s := fixtureScanner(map[string]string{
		"/job-search/":        `<a href="/vacancy/one/">One</a><a href="/job-search/page/2/" rel="next">Next</a><a href="https://unrelated.org/vacancy/external/">External</a>`,
		"/job-search/page/2/": `<a href="/vacancy/two/">Two</a>`,
		"/vacancy/one/":       `<h1 itemprop="title">Cook</h1><div itemprop="description">Prepare meals</div><span itemprop="validThrough">15/12/2026</span>`,
		"/vacancy/two/":       `<h1 itemprop="title">Officer</h1><div itemprop="description">Manage ICT systems</div><span itemprop="validThrough">18/12/2026</span>`,
	})
	out, ch := s.ScanCouncil(context.Background(), Council{Name: "Hackney", URL: "https://example.org/job-search/", Adapter: "hackney", Confirmed: true})
	if ch.Status != "checked" || len(out) != 2 || out[1].Deadline != "2026-12-18" || len(out[1].Matched) != 1 {
		t.Fatal(ch, out)
	}
}
func TestMidDevonExcludesNonVacancyLinks(t *testing.T) {
	n, _ := parseHTML(strings.NewReader(`<a href="/your-council/jobs/current-vacancies/ho08-accommodation-officer/">Job</a><a href="/your-council/jobs/current-vacancies/stay-updated/">Alerts</a>`))
	if got := councilPageLinks(n, "https://example.org/your-council/jobs/current-vacancies/", "middevon"); len(got.jobs) != 1 {
		t.Fatal(got)
	}
	n, _ = parseHTML(strings.NewReader(`<h1>Officer</h1><main id="mainContentMd">Full responsibilities. CLOSING DATE: 07 December 2026 at 5:00pm. Unfortunately we are unable to sponsor skilled worker visas at this time.</main>`))
	out := councilPageDetail(n, "https://example.org/job", Council{Name: "Mid Devon", Adapter: "middevon"})
	if len(out) != 1 || out[0].Deadline != "2026-12-07" || out[0].Sponsorship != "Advert says no visa sponsorship" || out[0].Posted != "" {
		t.Fatal(out)
	}
}
func TestEngageATSDoesNotApplyCannockFilterToOtherCouncils(t *testing.T) {
	card := `<p>1 Job openings</p><div class="ats-gray-panel"><button class="btn-search-results-view" data-param1="/view/1">View</button><p>Closing Date: 15/12/2026</p></div>`
	b, _ := json.Marshal(map[string]string{"searchResults": card})
	s := fixtureScanner(map[string]string{"/V2/Vacancy": "<h1>1 Job openings</h1>", "/V2/Vacancy/ApplySearchFilter": string(b)})
	urls, _, total, e := s.publicPortalLinks(context.Background(), Council{Name: "Bromley", URL: "https://bromley.example/V2/Vacancy", Adapter: "engageats"})
	if e != nil || total != 1 || len(urls) != 1 {
		t.Fatal(urls, total, e)
	}
	s = fixtureScanner(map[string]string{"/V2/Vacancy": "<h1>1 Job openings</h1>", "/V2/Vacancy/ApplySearchFilter": string(b)})
	urls, _, total, e = s.publicPortalLinks(context.Background(), Council{Name: "Cannock", URL: "https://staffordandcannockjobs.engageats.co.uk/V2/Vacancy", Adapter: "engageats"})
	if e != nil || total != 0 || len(urls) != 0 {
		t.Fatal(urls, total, e)
	}
}
func TestJointPortalPublishesOneAdvertWithBothCouncils(t *testing.T) {
	cs := []Council{{Name: "Richmond", URL: "https://shared.example/jobs"}, {Name: "Wandsworth", URL: "https://shared.example/jobs"}, {Name: "Other", URL: "https://other.example/jobs"}}
	out := sharedPortalJobs([]Job{{Council: "Richmond", URL: "https://shared.example/job/1"}, {Council: "Wandsworth", URL: "https://shared.example/job/1"}, {Council: "Other", URL: "https://shared.example/job/1"}}, cs)
	if len(out) != 2 || len(out[0].Councils) != 2 || out[1].Council != "Other" {
		t.Fatal(out)
	}
}

func TestDistrictPageReadsAdvertAndOrdinalDeadline(t *testing.T) {
	s := fixtureScanner(map[string]string{
		"/about-us/working-for-rbc/jobs/":         `<a href="/about-us/working-for-rbc/jobs/analyst/">Analyst</a><a href="https://other.example/about-us/working-for-rbc/jobs/other/">Other</a>`,
		"/about-us/working-for-rbc/jobs/analyst/": `<h1>Cookies</h1><main><h1>Analyst</h1><p>Closing Date: Sunday 6th December 2026 Midnight</p><p>Maintain ICT services.</p></main><h1>Site footer</h1>`,
	})
	out, ch := s.ScanCouncil(context.Background(), Council{Name: "Rushcliffe", URL: "https://example.org/about-us/working-for-rbc/jobs/", Adapter: "rushcliffe", Confirmed: true})
	if ch.Status != "checked" || len(out) != 1 || out[0].Title != "Analyst" || out[0].Deadline != "2026-12-06" || strings.Contains(out[0].Description, "Cookies") {
		t.Fatal(ch, out)
	}
}
