package tracker

import (
	"context"
	"encoding/xml"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var torbayJobPath = regexp.MustCompile(`^/jobs/[0-9]+/?$`)
var torbayDeadline = regexp.MustCompile(`(?i)Application Deadline:\s*(\d{1,2} [A-Za-z]+ \d{4})`)

func (s *Scanner) scanTorbay(ctx context.Context, c Council) ([]Job, Check) {
	ch := Check{Name: c.Name, URL: c.URL, CheckedAt: time.Now().UTC().Format(time.RFC3339), Status: "failed"}
	base, e := url.Parse(c.URL)
	if e != nil || !safeURL(c.URL) {
		ch.Message = "Invalid careers URL"
		return nil, ch
	}
	feed := base.ResolveReference(&url.URL{Path: "/jobs.rss"})
	b, e := s.data(ctx, feed.String())
	if e != nil {
		ch.Message = e.Error()
		if strings.Contains(ch.Message, "security challenge") {
			ch.Status = "blocked"
		}
		return nil, ch
	}
	var r struct {
		XMLName xml.Name `xml:"rss"`
		Items   []struct {
			Title  string `xml:"title"`
			Link   string `xml:"link"`
			Posted string `xml:"pubDate"`
			Body   string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
		} `xml:"channel>item"`
	}
	if xml.Unmarshal(b, &r) != nil || len(r.Items) == 0 {
		ch.Message = "No usable entries in the public vacancy feed"
		return nil, ch
	}
	seen := map[string]bool{}
	var jobs []Job
	for _, i := range r.Items {
		u, e := url.Parse(strings.TrimSpace(i.Link))
		title, desc := strip(i.Title), strip(i.Body)
		if e != nil || !safeURL(i.Link) || u.Host != base.Host || !torbayJobPath.MatchString(u.Path) || title == "" || desc == "" {
			continue
		}
		u.RawQuery = ""
		u.Fragment = ""
		if seen[u.String()] || len(jobs) >= s.MaxJobs {
			continue
		}
		seen[u.String()] = true
		j := newPageJob(c, u.String(), title, desc)
		if d, e := time.Parse(time.RFC1123Z, i.Posted); e == nil {
			j.Posted = d.Format("2006-01-02")
		}
		if m := torbayDeadline.FindStringSubmatch(desc); len(m) > 0 {
			j.Deadline = vacancyDate(m[1])
		}
		jobs = append(jobs, j)
	}
	ch.Reviewed = len(jobs)
	if len(jobs) == 0 {
		ch.Message = "No valid public job descriptions in the feed"
		return nil, ch
	}
	ch.Status = "partial"
	ch.Message = "Read published job descriptions from the public RSS feed. Completeness cannot be independently verified."
	return jobs, ch
}
