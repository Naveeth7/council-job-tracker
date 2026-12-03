package tracker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Anonymous read-only search, matching the public Workday careers interface.
func (s *Scanner) searchJSON(ctx context.Context, raw string, v any) ([]byte, error) {
	if e := s.allowed(ctx, raw); e != nil {
		return nil, e
	}
	body, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	for attempt := 0; attempt < 3; attempt++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(s.Delay * time.Duration(1<<attempt)):
		}
		req, e := http.NewRequestWithContext(ctx, "POST", raw, bytes.NewReader(body))
		if e != nil {
			return nil, e
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		res, e := s.Client.Do(req)
		if e != nil {
			if attempt < 2 {
				continue
			}
			return nil, e
		}
		b, re := io.ReadAll(io.LimitReader(res.Body, 5*1024*1024+1))
		res.Body.Close()
		if securityChallenge(b) {
			return nil, fmt.Errorf("recruitment provider security challenge blocks automated access; manual check required")
		}
		if res.StatusCode >= 500 && attempt < 2 {
			continue
		}
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("public search returned HTTP %d", res.StatusCode)
		}
		if re != nil || len(b) > 5*1024*1024 {
			return nil, fmt.Errorf("public search could not be fully read")
		}
		return b, nil
	}
	return nil, fmt.Errorf("public search failed")
}
func (s *Scanner) scanWorkday(ctx context.Context, c Council) ([]Job, Check) {
	ch := Check{Name: c.Name, URL: c.URL, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	out := []Job{}
	fail := func(e error) ([]Job, Check) {
		ch.Status = "failed"
		if strings.Contains(e.Error(), "security challenge") {
			ch.Status = "blocked"
		}
		if len(out) > 0 {
			ch.Status = "partial"
		}
		ch.Message = e.Error()
		return out, ch
	}
	u, e := url.Parse(c.URL)
	if e != nil || u.Hostname() != "hull.wd103.myworkdayjobs.com" || strings.Trim(u.Path, "/") != "en-GB/HCC" {
		return fail(fmt.Errorf("Workday source requires verification"))
	}
	api := "https://" + u.Host + "/wday/cxs/hull/HCC"
	seen := map[string]bool{}
	expected := -1
	for offset := 0; offset < s.MaxJobs && offset/20 < s.MaxPages; offset += 20 {
		b, e := s.searchJSON(ctx, api+"/jobs", map[string]any{"appliedFacets": map[string]any{}, "limit": 20, "offset": offset, "searchText": ""})
		if e != nil {
			return fail(e)
		}
		var page struct {
			Total *int `json:"total"`
			Jobs  []struct {
				Path string `json:"externalPath"`
			} `json:"jobPostings"`
		}
		if json.Unmarshal(b, &page) != nil || page.Total == nil || *page.Total < 0 {
			return fail(fmt.Errorf("invalid Workday vacancy inventory"))
		}
		expected = *page.Total
		if len(page.Jobs) == 0 && offset < expected {
			return fail(fmt.Errorf("Workday search stopped before its advertised total"))
		}
		for _, summary := range page.Jobs {
			if !strings.HasPrefix(summary.Path, "/job/") || strings.Contains(summary.Path, "..") || seen[summary.Path] {
				continue
			}
			seen[summary.Path] = true
			b, e := s.data(ctx, api+summary.Path)
			if e != nil {
				continue
			}
			var d struct {
				Info struct {
					Title       string `json:"title"`
					Description string `json:"jobDescription"`
					Posted      string `json:"startDate"`
					Deadline    string `json:"endDate"`
					Location    string `json:"location"`
					URL         string `json:"externalUrl"`
				} `json:"jobPostingInfo"`
			}
			if json.Unmarshal(b, &d) != nil || strip(d.Info.Title) == "" || strip(d.Info.Description) == "" {
				continue
			}
			j := d.Info
			link, e := url.Parse(j.URL)
			if e != nil || link.Host != u.Host || !safeURL(j.URL) {
				continue
			}
			sum := sha256.Sum256([]byte(c.Name + "|" + summary.Path))
			out = append(out, Job{ID: hex.EncodeToString(sum[:12]), Council: c.Name, Employer: c.Name, Title: strip(j.Title), Description: strip(j.Description), URL: j.URL, Location: j.Location, Posted: vacancyDate(j.Posted), Deadline: vacancyDate(j.Deadline), Matched: Matches(strip(j.Title) + " " + strip(j.Description)), Sponsorship: "Not stated — verify with employer"})
			ch.Reviewed++
		}
		if offset+len(page.Jobs) >= expected {
			break
		}
	}
	ch.Status = "checked"
	ch.Message = fmt.Sprintf("Read %d full vacancy descriptions from Hull's public Workday portal; advertised %d across all categories.", ch.Reviewed, expected)
	if len(out) != expected {
		ch.Status = "partial"
		ch.Message += " Some details were unavailable or the page/job limit was reached."
	}
	return out, ch
}
