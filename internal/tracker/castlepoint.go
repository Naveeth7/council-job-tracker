package tracker

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

func castlePointDates(n *html.Node, raw string) map[string]Job {
	out := map[string]Job{}
	base, _ := url.Parse(raw)
	walk(n, func(x *html.Node) {
		if x.Data != "tr" {
			return
		}
		var jobURL, deadline string
		walk(x, func(y *html.Node) {
			if y.Data == "td" {
				if d := vacancyDate(text(y)); d != "" {
					deadline = d
				}
			}
			if y.Data != "a" {
				return
			}
			ref, e := url.Parse(attr(y, "href"))
			if e != nil {
				return
			}
			u := base.ResolveReference(ref)
			if u.Host == base.Host && safeURL(u.String()) && strings.EqualFold(u.Query().Get("fa"), "jobs.viewFormStartPage") && u.Query().Get("uidForm") != "" {
				u.Fragment = ""
				jobURL = u.String()
			}
		})
		if jobURL != "" {
			out[jobURL] = Job{Deadline: deadline}
		}
	})
	return out
}

func castlePointDetail(n *html.Node, raw string, c Council, deadline string) []Job {
	var title, desc string
	walk(n, func(x *html.Node) {
		if !hasClass(x, "jobsContainer") {
			return
		}
		for y := x.FirstChild; y != nil; y = y.NextSibling {
			if y.Data == "h1" {
				title = text(y)
			}
			if hasClass(y, "startPage") {
				desc = text(y)
			}
		}
	})
	if title == "" || desc == "" {
		return nil
	}
	j := newPageJob(c, raw, title, desc)
	j.Deadline = deadline
	return []Job{j}
}
