package tracker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"golang.org/x/net/html"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

func vacancyDate(s string) string {
	s = strings.TrimSpace(strip(s))
	for _, layout := range []string{"20060102", "2006-01-02", "02/01/2006", "2/1/2006", "02 Jan 2006", "2 January 2006", "2 January, 2006", time.RFC3339} {
		if d, e := time.Parse(layout, s); e == nil {
			return d.Format("2006-01-02")
		}
	}
	if len(s) > 10 {
		if d, e := time.Parse("2006-01-02", s[:10]); e == nil {
			return d.Format("2006-01-02")
		}
	}
	return ""
}
func firstValue(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v := strip(str(m[k])); v != "" {
			return v
		}
	}
	return ""
}
func (s *Scanner) scanITrent(ctx context.Context, c Council) ([]Job, Check) {
	ch := Check{Name: c.Name, URL: c.URL, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	fail := func(msg string) ([]Job, Check) {
		ch.Status = "failed"
		if strings.Contains(msg, "security challenge") {
			ch.Status = "blocked"
		}
		ch.Message = msg
		return nil, ch
	}
	n, e := s.page(ctx, c.URL)
	if e != nil {
		return fail(e.Error())
	}
	base, _ := url.Parse(c.URL)
	params := url.Values{}
	for key, values := range base.Query() {
		if strings.EqualFold(key, "WVID") {
			params.Set("WVID", values[0])
		}
	}
	// The public search page creates an anonymous session. Keep it in memory only.
	walk(n, func(x *html.Node) {
		if x.Data != "form" || !(strings.EqualFold(attr(x, "id"), "ETREC179GF") || strings.EqualFold(attr(x, "id"), "ETREC105GF")) {
			return
		}
		action, err := url.Parse(attr(x, "action"))
		if err != nil {
			return
		}
		for _, key := range []string{"WVID", "USESSION", "LANG"} {
			if v := action.Query().Get(key); v != "" {
				params.Set(key, v)
			}
		}
	})
	if params.Get("WVID") == "" || params.Get("USESSION") == "" {
		return fail("Public portal session could not be initialised; no vacancies were confirmed.")
	}
	endpoint := func(name string, q url.Values) string {
		ref := &url.URL{Path: name, RawQuery: q.Encode()}
		return base.ResolveReference(ref).String()
	}
	data, e := s.data(ctx, endpoint("etrec106gf.json", params))
	if e != nil {
		return fail(e.Error())
	}
	var listing struct {
		Results []map[string]any `json:"results"`
		Search  struct {
			Total portalNumber `json:"total_rec"`
			To    portalNumber `json:"rec_to"`
		} `json:"search"`
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields["results"] == nil || fields["search"] == nil {
		keys := []string{}
		for k := range fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return fail("Public vacancy search returned an unexpected response; field names: " + strings.Join(keys, ", "))
	}
	var searchFields map[string]json.RawMessage
	if json.Unmarshal(fields["search"], &searchFields) == nil && string(searchFields["total_rec"]) == `""` {
		var labels map[string]string
		results := strings.Join(strings.Fields(string(fields["results"])), "")
		// The public UI treats an empty results collection as no matches.
		// Require the provider's empty-board wording and no record range.
		emptyRange := func(raw json.RawMessage) bool {
			return string(raw) == `""` || string(raw) == "0" || string(raw) == `"0"`
		}
		if (results == "{}" || results == "[]") &&
			emptyRange(searchFields["rec_from"]) && emptyRange(searchFields["rec_to"]) &&
			json.Unmarshal(fields["text"], &labels) == nil &&
			strings.EqualFold(strings.TrimSpace(labels["message"]), "Unfortunately, there are no jobs currently available") {
			ch.Status = "checked"
			ch.Message = "The public iTrent board returned no vacancies."
			return nil, ch
		}
	}

	if json.Unmarshal(fields["search"], &searchFields) != nil || len(searchFields["total_rec"]) == 0 || string(searchFields["total_rec"]) == "null" || string(searchFields["total_rec"]) == `""` {
		return fail("Public vacancy search did not provide a valid total")
	}
	// Some iTrent versions represent an explicitly empty result set as {}.
	var emptyObject map[string]json.RawMessage
	if strings.HasPrefix(strings.TrimSpace(string(fields["results"])), "{") && json.Unmarshal(fields["results"], &emptyObject) == nil && len(emptyObject) == 0 {
		fields["results"] = json.RawMessage(`[]`)
		data, _ = json.Marshal(fields)
	}
	if e = json.Unmarshal(data, &listing); e != nil {
		if mismatch, ok := e.(*json.UnmarshalTypeError); ok {
			return fail("Public vacancy search field has an unexpected type: " + mismatch.Field + " (" + mismatch.Value + ")")
		}
		return fail("Public vacancy search returned unreadable data.")
	}
	if len(listing.Results) == 0 && int(listing.Search.Total) != 0 {
		return fail("Vacancy count was advertised but no records were readable.")
	}
	// Follow the portal's advertised record ranges, never assume one page is all jobs.
	rows := append([]map[string]any{}, listing.Results...)
	paginationIncomplete := false
	for page := 1; int(listing.Search.To) < int(listing.Search.Total); page++ {
		if page >= s.MaxPages || len(rows) >= s.MaxJobs || int(listing.Search.To) < 1 {
			paginationIncomplete = true
			break
		}
		previous := int(listing.Search.To)
		q := url.Values{}
		for k, v := range params {
			q[k] = append([]string{}, v...)
		}
		pp := len(listing.Results)
		if pp < 1 {
			paginationIncomplete = true
			break
		}
		to := previous + pp
		if to > int(listing.Search.Total) {
			to = int(listing.Search.Total)
		}
		q.Set("RESULTS_PP", fmt.Sprint(pp))
		q.Set("TOTAL_REC", fmt.Sprint(int(listing.Search.Total)))
		q.Set("REC_FROM", fmt.Sprint(previous+1))
		q.Set("REC_TO", fmt.Sprint(to))
		b, err := s.data(ctx, endpoint("etrec106gf.json", q))
		if err != nil {
			paginationIncomplete = true
			break
		}
		// Do not let json.Unmarshal reuse maps retained from the previous page.
		listing.Results = nil
		if json.Unmarshal(b, &listing) != nil || len(listing.Results) == 0 || int(listing.Search.To) <= previous {
			paginationIncomplete = true
			break
		}
		rows = append(rows, listing.Results...)
	}
	out := []Job{}
	failures := 0
	seen := map[string]bool{}
	for _, row := range rows {
		id := str(row["vacancy_id"])
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		q := url.Values{}
		for k, v := range params {
			q[k] = append([]string{}, v...)
		}
		q.Set("VACANCY_ID", id)
		b, err := s.data(ctx, endpoint("etrec107gf.json", q))
		if err != nil {
			failures++
			continue
		}
		var details []map[string]any
		if json.Unmarshal(b, &details) != nil || len(details) == 0 {
			failures++
			continue
		}
		detail := details[0]
		title := firstValue(row, "job_title")
		if title == "" {
			title = firstValue(detail, "job_titles", "job_title")
		}
		desc := firstValue(detail, "job_description")
		if title == "" || desc == "" {
			failures++
			continue
		}
		publicParams := url.Values{"WVID": {params.Get("WVID")}, "VACANCY_ID": {id}}
		raw := endpoint("ETREC107GF.open", publicParams)
		sum := sha256.Sum256([]byte(c.Name + "|itrent:" + id))
		posted := vacancyDate(str(detail["vacancy_d"]))
		if posted == "" {
			posted = vacancyDate(str(detail["date_posted"]))
		}
		j := Job{ID: hex.EncodeToString(sum[:12]), Council: c.Name, Employer: c.Name, Title: title, URL: raw, Description: desc, Posted: posted, Deadline: vacancyDate(firstValue(detail, "app_close_d", "app_clo_d")), Location: firstValue(detail, "location"), Salary: firstValue(detail, "salary"), Matched: Matches(title + " " + desc), Sponsorship: "Not stated — verify with employer"}
		if j.Deadline == "" {
			j.Deadline = vacancyDate(str(row["app_close_d"]))
		}
		for _, phrase := range []string{"unable to offer visa sponsorship", "cannot offer visa sponsorship", "do not offer visa sponsorship", "sponsorship is not available for this post", "not eligible for sponsorship"} {
			if strings.Contains(strings.ToLower(desc), phrase) {
				j.Sponsorship = "Advert says no visa sponsorship"
			}
		}
		out = append(out, j)
		ch.Reviewed++
	}
	ch.Status = "checked"
	ch.Message = fmt.Sprintf("Reviewed %d full vacancy descriptions from the public portal API across all categories; advertised %d.", ch.Reviewed, int(listing.Search.Total))
	if failures > 0 || paginationIncomplete || int(listing.Search.Total) > len(out) {
		ch.Status = "partial"
		ch.Message += fmt.Sprintf(" Incomplete coverage: %d descriptions unavailable or additional records not retrieved.", failures)
	}
	return out, ch
}

// iTrent versions encode record ranges as either JSON numbers or strings.
type portalNumber int

func (n *portalNumber) UnmarshalJSON(b []byte) error {
	value := strings.TrimSpace(string(b))
	if strings.HasPrefix(value, `"`) {
		if json.Unmarshal(b, &value) != nil {
			return fmt.Errorf("invalid vacancy count")
		}
	}
	if value == "" {
		*n = 0
		return nil
	}
	v, e := strconv.Atoi(value)
	if e != nil || v < 0 {
		return fmt.Errorf("invalid vacancy count")
	}
	*n = portalNumber(v)
	return nil
}
