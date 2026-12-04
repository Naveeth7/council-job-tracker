package tracker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"golang.org/x/net/html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var pagerEvent = regexp.MustCompile(`^javascript:__doPostBack\('([^']+)','([^']*)'\)`)
var eployPath = regexp.MustCompile(`(?i)^(?:/apply)?/vacancies/[0-9]+/[^/]+\.html$`)

func eployNext(n *html.Node) url.Values {
	var event []string
	walk(n, func(x *html.Node) {
		if x.Data == "a" && strings.EqualFold(strings.TrimSpace(text(x)), "Next") {
			m := pagerEvent.FindStringSubmatch(attr(x, "href"))
			if len(m) == 3 && strings.Contains(m[1], "VacancyPager") {
				event = m
			}
		}
	})
	if len(event) != 3 {
		return nil
	}
	q := url.Values{}
	walk(n, func(x *html.Node) {
		if x.Data == "input" && strings.EqualFold(attr(x, "type"), "hidden") && strings.HasPrefix(attr(x, "name"), "__") {
			q.Set(attr(x, "name"), attr(x, "value"))
		}
	})
	q.Set("__EVENTTARGET", event[1])
	q.Set("__EVENTARGUMENT", event[2])
	return q
}

// Only public search paging events are submitted; never application/login forms.
func (s *Scanner) scanEploy(ctx context.Context, c Council) ([]Job, Check) {
	ch := Check{Name: c.Name, URL: c.URL, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	out := []Job{}
	seen := map[string]bool{}
	var form url.Values
	expected := -1
	partial := false
	failures := 0
	for p := 0; p < s.MaxPages; p++ {
		b, e := s.requestData(ctx, c.URL, form, nil)
		if e != nil {
			ch.Message = e.Error()
			partial = true
			break
		}
		n, e := parseHTML(strings.NewReader(string(b)))
		if e != nil {
			partial = true
			break
		}
		if m := regexp.MustCompile(`(?i)\b(\d+)\s+Vacancies\b`).FindStringSubmatch(text(n)); len(m) > 1 {
			v, _ := strconv.Atoi(m[1])
			if v > expected {
				expected = v
			}
		}
		base, _ := url.Parse(c.URL)
		urls := []string{}
		walk(n, func(x *html.Node) {
			if x.Data != "a" {
				return
			}
			r, e := url.Parse(attr(x, "href"))
			if e != nil {
				return
			}
			u := base.ResolveReference(r)
			if u.Host == base.Host && eployPath.MatchString(u.Path) && !seen[u.String()] {
				seen[u.String()] = true
				urls = append(urls, u.String())
			}
		})
		for _, u := range urls {
			if len(out) >= s.MaxJobs {
				partial = true
				break
			}
			detail, e := s.page(ctx, u)
			if e != nil {
				failures++
				continue
			}
			jobs := parseJobs(detail, u, c.Name)
			if len(jobs) == 0 {
				failures++
				continue
			}
			ch.Reviewed++
			out = append(out, jobs...)
		}
		next := eployNext(n)
		if next == nil {
			break
		}
		if p == s.MaxPages-1 || (form != nil && next.Get("__EVENTARGUMENT") == form.Get("__EVENTARGUMENT")) {
			partial = true
			break
		}
		form = next
	}
	if ch.Message != "" && len(out) == 0 {
		ch.Status = "failed"
		if strings.Contains(ch.Message, "security challenge") {
			ch.Status = "blocked"
		}
		return out, ch
	}
	ch.Status = "checked"
	ch.Message = fmt.Sprintf("Reviewed %d full adverts across all portal categories; advertised %d. Includes partner/school adverts where shown; verify the employer.", ch.Reviewed, expected)
	if partial || failures > 0 || len(out) != expected {
		ch.Status = "partial"
		ch.Message += fmt.Sprintf(" Incomplete coverage: %d descriptions unavailable; collected %d.", failures, len(out))
	}
	return out, ch
}
func semanticJob(n *html.Node, raw, council string) []Job {
	v := map[string]string{}
	descriptions := []string{}
	seenDescription := map[string]bool{}
	fields := map[string]string{}
	label := ""
	walk(n, func(x *html.Node) {
		if p := attr(x, "itemprop"); p != "" {
			value := attr(x, "content")
			if value == "" {
				value = text(x)
			}
			if p == "description" && value != "" && !seenDescription[value] {
				seenDescription[value] = true
				descriptions = append(descriptions, value)
			}
			if len(value) > len(v[p]) {
				v[p] = value
			}
		}
		if x.Data == "dt" {
			label = text(x)
		}
		if x.Data == "dd" && label != "" {
			fields[label] = text(x)
			label = ""
		}
	})
	title, desc := v["title"], strings.Join(descriptions, " ")
	if title == "" || desc == "" {
		return nil
	}
	deadline := vacancyDate(v["validThrough"])
	if deadline == "" {
		deadline = vacancyDate(fields["Closing Date"])
	}
	if deadline == "" {
		if m := regexp.MustCompile(`(?i)closing date:\s*(\d{1,2}/\d{1,2}/\d{4})`).FindStringSubmatch(desc); len(m) > 1 {
			deadline = vacancyDate(m[1])
		}
	}
	sum := sha256.Sum256([]byte(council + "|" + raw))
	return []Job{{ID: hex.EncodeToString(sum[:12]), Council: council, Title: title, Description: desc, URL: raw, Deadline: deadline, Posted: vacancyDate(v["datePosted"]), Location: fields["Location"], Salary: fields["Salary details"], Matched: Matches(title + " " + desc), Sponsorship: "Not stated — verify with employer"}}
}
func expandedLinks(n *html.Node, base, adapter string) pageLinks {
	b, _ := url.Parse(base)
	out := pageLinks{jobs: []string{}}
	seen := map[string]bool{}
	walk(n, func(x *html.Node) {
		if x.Data != "a" {
			return
		}
		r, e := url.Parse(attr(x, "href"))
		if e != nil {
			return
		}
		u := b.ResolveReference(r)
		if u.Host != b.Host || !safeURL(u.String()) {
			return
		}
		u.Fragment = ""
		p := strings.ToLower(u.Path)
		job := (adapter == "sap" && strings.Contains(p, "/job/")) || (adapter == "essex" && regexp.MustCompile(`^/apply/[^/]+-[0-9]+/?$`).MatchString(p))
		if job && !seen[u.String()] {
			seen[u.String()] = true
			out.jobs = append(out.jobs, u.String())
		}
		label := strings.ToLower(strings.TrimSpace(text(x)))
		if attr(x, "rel") == "next" || label == "next" || label == "next page" || attr(x, "aria-label") == "Next" {
			out.next = u.String()
		}
	})
	if adapter == "sap" && out.next == "" {
		current := 0
		walk(n, func(x *html.Node) {
			if x.Data == "a" && attr(x, "aria-current") == "page" {
				current, _ = strconv.Atoi(strings.TrimPrefix(attr(x, "title"), "Page "))
			}
		})
		if current > 0 {
			best := int(^uint(0) >> 1)
			walk(n, func(x *html.Node) {
				if x.Data != "a" {
					return
				}
				number, e := strconv.Atoi(strings.TrimPrefix(attr(x, "title"), "Page "))
				if e != nil || number <= current || number >= best {
					return
				}
				r, e := url.Parse(attr(x, "href"))
				if e != nil {
					return
				}
				u := b.ResolveReference(r)
				if u.Host == b.Host && safeURL(u.String()) {
					best = number
					out.next = u.String()
				}
			})
		}
	}

	return out
}
