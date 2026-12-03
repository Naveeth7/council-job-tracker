package tracker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"golang.org/x/net/html"
	"net/url"
	"strings"
	"time"
)

// Devon's public site serves its read-only search through this published API.
func (s *Scanner) scanDevon(ctx context.Context, c Council) ([]Job, Check) {
	ch := Check{Name: c.Name, URL: c.URL, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	out := []Job{}
	fail := func(e error) ([]Job, Check) {
		ch.Status = "failed"
		if len(out) > 0 {
			ch.Status = "partial"
		}
		ch.Message = e.Error()
		return out, ch
	}
	// Verify that the current careers page still publishes the known API origin.
	n, e := s.page(ctx, c.URL)
	if e != nil {
		return fail(e)
	}
	script := ""
	base, _ := url.Parse(c.URL)
	walk(n, func(x *html.Node) {
		if x.Data == "script" && strings.Contains(attr(x, "src"), "/pages/jobs-") {
			script = attr(x, "src")
		}
	})
	if script == "" {
		return fail(fmt.Errorf("Devon public search script changed; connector requires review"))
	}
	r, e := url.Parse(script)
	if e != nil {
		return fail(e)
	}
	u := base.ResolveReference(r)
	if u.Host != base.Host {
		return fail(fmt.Errorf("Devon search script changed host"))
	}
	b, e := s.data(ctx, u.String())
	if e != nil {
		return fail(e)
	}
	const endpoint = "https://devonjobs-admin.vercel.app/api/jobs/"
	if !strings.Contains(string(b), endpoint+"getJobs") || !strings.Contains(string(b), endpoint+"count") {
		return fail(fmt.Errorf("Devon public API could not be verified from its careers page"))
	}
	search := map[string]any{"published": true, "archived": false}
	body := map[string]any{"search": search, "skip": 0, "take": 24}
	b, e = s.searchJSON(ctx, endpoint+"count", body)
	if e != nil {
		return fail(e)
	}
	var count struct {
		Count *int `json:"_count"`
	}
	if json.Unmarshal(b, &count) != nil || count.Count == nil || *count.Count < 0 {
		return fail(fmt.Errorf("invalid Devon public vacancy count"))
	}
	expected := *count.Count
	seen := map[string]bool{}
	read := 0
	complete := true
	for offset := 0; offset < expected; offset += 24 {
		if offset >= s.MaxJobs || offset/24 >= s.MaxPages {
			complete = false
			break
		}
		body["skip"] = offset
		b, e = s.searchJSON(ctx, endpoint+"getJobs", body)
		if e != nil {
			return fail(e)
		}
		var jobs []struct {
			ID            string `json:"id"`
			Title         string `json:"title"`
			Slug          string `json:"slug"`
			Description   string `json:"advertText"`
			Salary        string `json:"salary"`
			Location      string `json:"workPostCode"`
			Deadline      string `json:"closingDate"`
			Posted        string `json:"scheduledPublishTime"`
			Published     bool   `json:"published"`
			Archived      bool   `json:"archived"`
			Organisations []struct {
				Name string `json:"organisation"`
			} `json:"organisation"`
		}
		if json.Unmarshal(b, &jobs) != nil || len(jobs) == 0 {
			return fail(fmt.Errorf("Devon search stopped before its advertised total"))
		}
		for _, j := range jobs {
			if j.ID == "" || seen[j.ID] {
				continue
			}
			seen[j.ID] = true
			read++
			belongs := false
			for _, o := range j.Organisations {
				if o.Name == "Devon County Council" {
					belongs = true
				}
			}
			if !belongs {
				continue
			}
			if !j.Published || j.Archived || j.Slug == "" || strip(j.Title) == "" || strip(j.Description) == "" {
				complete = false
				continue
			}
			sum := sha256.Sum256([]byte(c.Name + "|" + j.ID))
			out = append(out, Job{ID: hex.EncodeToString(sum[:12]), Council: c.Name, Employer: "Devon County Council", Title: strip(j.Title), Description: strip(j.Description), URL: "https://www.devonjobs.gov.uk/job/" + url.PathEscape(j.Slug), Salary: j.Salary, Location: j.Location, Deadline: vacancyDate(j.Deadline), Posted: vacancyDate(j.Posted), Matched: Matches(strip(j.Title) + " " + strip(j.Description)), Sponsorship: "Not stated — verify with employer"})
			ch.Reviewed++
		}
	}
	ch.Status = "checked"
	ch.Message = fmt.Sprintf("Read %d public listings across all categories and collected %d full adverts whose employer is Devon County Council. Other employers on DevonJobs are excluded.", read, len(out))
	if !complete || read != expected {
		ch.Status = "partial"
		ch.Message += " The published inventory could not be completely reviewed."
	}
	return out, ch
}
