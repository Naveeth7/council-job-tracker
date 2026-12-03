package tracker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Modern SAP careers search: the same anonymous endpoint used by the site's UI.
func (s *Scanner) scanSAPModern(ctx context.Context, c Council) ([]Job, Check) {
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
	base, _ := url.Parse(c.URL)
	if base.Host != "cityoflondon.jobs.hr.cloud.sap" {
		return fail(fmt.Errorf("SAP modern source requires verification"))
	}
	seen := map[string]bool{}
	expected := -1
	for p := 0; p < s.MaxPages && len(seen) < s.MaxJobs; p++ {
		b, e := s.searchJSON(ctx, "https://"+base.Host+"/services/recruiting/v1/jobs", map[string]any{"keywords": "", "locale": "en_GB", "location": "", "pageNumber": p, "sortBy": "recent"})
		if e != nil {
			return fail(e)
		}
		var data struct {
			Total *int `json:"totalJobs"`
			Items []struct {
				R struct {
					ID    string `json:"id"`
					Slug  string `json:"unifiedUrlTitle"`
					Start string `json:"unifiedStandardStart"`
					End   string `json:"unifiedStandardEnd"`
				} `json:"response"`
			} `json:"jobSearchResult"`
		}
		if json.Unmarshal(b, &data) != nil || data.Total == nil || *data.Total < 0 {
			return fail(fmt.Errorf("invalid SAP public vacancy inventory"))
		}
		expected = *data.Total
		before := len(seen)
		for _, item := range data.Items {
			j := item.R
			if !regexp.MustCompile(`^[0-9]+$`).MatchString(j.ID) || j.Slug == "" || strings.Contains(j.Slug, "/") || seen[j.ID] {
				continue
			}
			seen[j.ID] = true
			raw := "https://" + base.Host + "/job/" + j.Slug + "/" + j.ID + "-en_GB"
			n, e := s.page(ctx, raw)
			if e != nil {
				continue
			}
			jobs := parseJobs(n, raw, c.Name)
			if len(jobs) == 0 {
				jobs = semanticJob(n, raw, c.Name)
			}
			if len(jobs) == 0 {
				continue
			}
			for i := range jobs {
				if jobs[i].Posted == "" {
					jobs[i].Posted = vacancyDate(j.Start)
				}
				if jobs[i].Deadline == "" {
					jobs[i].Deadline = vacancyDate(j.End)
				}
			}
			ch.Reviewed++
			out = append(out, jobs...)
		}
		if len(seen) >= expected {
			break
		}
		if len(seen) == before {
			return fail(fmt.Errorf("SAP search repeated a page before its published total"))
		}
	}
	ch.Status = "checked"
	ch.Message = fmt.Sprintf("Reviewed %d full adverts from the City of London public SAP portal; advertised %d across all categories.", ch.Reviewed, expected)
	if ch.Reviewed != expected {
		ch.Status = "partial"
		ch.Message += " Some descriptions were unavailable or collection limits were reached."
	}
	return out, ch
}
