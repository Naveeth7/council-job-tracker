package tracker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"golang.org/x/net/html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func newPageJob(c Council, raw, title, desc string) Job {
	sum := sha256.Sum256([]byte(c.Name + "|" + raw))
	return Job{ID: hex.EncodeToString(sum[:12]), Council: c.Name, Employer: c.Name, URL: raw, Title: title, Description: desc, Sponsorship: "Not stated — verify with employer", Matched: Matches(title + " " + desc)}
}

// Ealing publishes the entire anonymous external search in its server-rendered
// Angular state, including adverts beyond the first visible page.
func (s *Scanner) scanEaling(ctx context.Context, c Council) ([]Job, Check) {
	ch := Check{Name: c.Name, URL: c.URL, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	n, e := s.page(ctx, c.URL)
	if e != nil {
		ch.Status = "failed"
		ch.Message = e.Error()
		return nil, ch
	}
	var state struct {
		Search struct {
			Parameters struct {
				SiteType string `json:"siteType"`
				SiteID   string `json:"careersSiteObfuscatedId"`
			} `json:"parameters"`
			Result struct {
				Jobs []struct {
					ID          string `json:"jobPostId"`
					SiteID      string `json:"obfuscatedId"`
					Title       string `json:"jobTitle"`
					Description string `json:"jobDescription"`
					Salary      string `json:"salaryDisplay"`
					Address     string `json:"address"`
					Posted      string `json:"dateCreated"`
					Deadline    string `json:"expiryDate"`
				} `json:"careersSiteVacancies"`
			} `json:"result"`
		} `json:"vacancy-search"`
	}
	valid := false
	walk(n, func(x *html.Node) {
		if x.Data == "script" && attr(x, "id") == "ng-state" && x.FirstChild != nil {
			valid = json.Unmarshal([]byte(x.FirstChild.Data), &state) == nil
		}
	})
	if !valid || state.Search.Parameters.SiteType != "External" || state.Search.Parameters.SiteID == "" {
		ch.Status = "needs_attention"
		ch.Message = "Public external vacancy state was missing or changed; no complete scan confirmed."
		return nil, ch
	}
	out := []Job{}
	seen := map[string]bool{}
	failures := 0
	for _, v := range state.Search.Result.Jobs {
		if v.SiteID != state.Search.Parameters.SiteID || !regexp.MustCompile(`^[0-9]+$`).MatchString(v.ID) || strings.TrimSpace(v.Title) == "" || strip(v.Description) == "" {
			failures++
			continue
		}
		if seen[v.ID] {
			continue
		}
		seen[v.ID] = true
		if len(out) >= s.MaxJobs {
			failures++
			continue
		}
		j := newPageJob(c, strings.TrimSuffix(c.URL, "/vacancies")+"/job/"+v.ID, strip(v.Title), strip(v.Description))
		j.Salary = strip(v.Salary)
		j.Location = strip(v.Address)
		j.Posted = vacancyDate(v.Posted)
		j.Deadline = vacancyDate(v.Deadline)
		out = append(out, j)
	}
	expected := -1
	if m := regexp.MustCompile(`\b\d+\s*[-–]\s*\d+\s+of\s+(\d+)\b`).FindStringSubmatch(text(n)); len(m) > 1 {
		expected, _ = strconv.Atoi(m[1])
	}
	ch.Reviewed = len(out)
	ch.Status = "checked"
	ch.Message = fmt.Sprintf("Read %d full external adverts from the council's published search state across all categories.", len(out))
	if failures > 0 || expected < 0 || expected != len(out) {
		ch.Status = "partial"
		ch.Message += fmt.Sprintf(" Coverage not confirmed: visible total %d; %d invalid or unavailable adverts.", expected, failures)
	}
	return out, ch
}

func councilPageLinks(n *html.Node, raw, adapter string) pageLinks {
	base, _ := url.Parse(raw)
	out := pageLinks{jobs: []string{}}
	seen := map[string]bool{}
	patterns := map[string]string{"rother": `^/jobs/[^/]+/?$`, "rushcliffe": `^/about-us/working-for-rbc/jobs/[^/]+/?$`, "haringey": `^/jobs/[^/]+/?$`, "hackney": `^/vacancy/[^/]+/?$`, "middevon": `^/your-council/jobs/current-vacancies/[a-z]{2}[0-9]+-[^/]+/?$`}
	pattern := regexp.MustCompile(patterns[adapter])
	walk(n, func(x *html.Node) {
		if x.Data != "a" {
			return
		}
		u := resolvePublicURL(base, attr(x, "href"))
		if u == "" {
			return
		}
		p, _ := url.Parse(u)
		p.Fragment = ""
		u = p.String()
		if pattern.MatchString(strings.ToLower(p.Path)) && !seen[u] {
			out.jobs = append(out.jobs, u)
			seen[u] = true
		}
		label := strings.ToLower(strings.TrimSpace(text(x)))
		if attr(x, "rel") == "next" || label == "next page" || label == "next" || strings.Contains(strings.ToLower(attr(x, "title")), "next page") {
			// Paging stays within the published vacancy directory.
			root := "/vacancies/"
			if adapter == "hackney" {
				root = "/job-search/"
			}
			if adapter == "middevon" {
				return
			}
			if strings.HasPrefix(p.Path, root) {
				out.next = u
			}
		}
	})
	return out
}

func councilPageDetail(n *html.Node, raw string, c Council) []Job {
	if c.Adapter == "hackney" {
		return semanticJob(n, raw, c.Name)
	}
	title, desc := "", ""
	walk(n, func(x *html.Node) {
		if x.Data == "h1" && c.Adapter != "rother" && c.Adapter != "rushcliffe" {
			title = text(x)
		}
		if x.Data == "main" && (c.Adapter == "rother" || c.Adapter == "rushcliffe") {
			walk(x, func(y *html.Node) {
				if y.Data == "h1" && title == "" {
					title = text(y)
				}
				if c.Adapter == "rother" && y.Data == "article" && hasClass(y, "readspeaker-content") {
					desc = text(y)
				}
			})
			if c.Adapter == "rushcliffe" {
				desc = text(x)
			}
		}
		if c.Adapter == "haringey" && hasClass(x, "jobListPage") {
			desc = text(x)
		}
		if c.Adapter == "middevon" && x.Data == "main" && attr(x, "id") == "mainContentMd" {
			desc = text(x)
		}
	})
	if title == "" || desc == "" {
		return nil
	}
	j := newPageJob(c, raw, title, desc)
	for _, pattern := range []string{`(?i)closing date\s*:?\s*(?:[A-Za-z]+\s+)?(\d{1,2})(?:st|nd|rd|th)?\s+([A-Za-z]+\s+\d{4})`, `(?i)closing date\s*:?\s*(\d{1,2}/\d{1,2}/\d{4})`} {
		if m := regexp.MustCompile(pattern).FindStringSubmatch(desc); len(m) > 1 {
			dateText := m[1]
			if len(m) == 3 {
				dateText += " " + m[2]
			}
			j.Deadline = vacancyDate(dateText)
			if j.Deadline != "" {
				break
			}
		}
	}
	if m := regexp.MustCompile(`(?i)salary\s*:\s*(.{1,130}?)(?:\s+Location:|\s+Contract Type:|\s+LOCATION:)`).FindStringSubmatch(desc); len(m) > 1 {
		j.Salary = m[1]
	}
	if m := regexp.MustCompile(`(?i)location\s*:\s*(.{1,100}?)(?:\s+Closing Date:|\s+Contract Type:|\s+We have|\s+Contract Terms)`).FindStringSubmatch(desc); len(m) > 1 {
		j.Location = m[1]
	}
	if strings.Contains(strings.ToLower(desc), "unable to sponsor skilled worker visas") {
		j.Sponsorship = "Advert says no visa sponsorship"
	}
	// Prefer explicit publication dates from valid source JobPosting data.
	if jobs := parseJobs(n, raw, c.Name); len(jobs) == 1 {
		j.Posted = jobs[0].Posted
		if j.Deadline == "" {
			j.Deadline = jobs[0].Deadline
		}
	}
	return []Job{j}
}
