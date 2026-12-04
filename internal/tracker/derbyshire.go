package tracker

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var derbyshireCount = regexp.MustCompile(`(?i)^(?:There are currently )?([0-9]+)\s+(?:jobs? matched out of [0-9]+ vacancies|vacancies(?: found)?|jobs? found|jobs? on this site)$`)

func derbyshireTotal(n *html.Node) int {
	total := -1
	walk(n, func(x *html.Node) {
		if x.Data != "h2" {
			return
		}
		if m := derbyshireCount.FindStringSubmatch(text(x)); len(m) == 2 {
			if v, e := strconv.Atoi(m[1]); e == nil {
				total = v
			}
		}
	})
	return total
}

func derbyshireDetail(n *html.Node, raw, council string) []Job {
	j := Job{Council: council, URL: raw, Sponsorship: "Not stated — verify with employer"}
	walk(n, func(x *html.Node) {
		if attr(x, "id") == "jobDetailsTitle" {
			for y := x.FirstChild; y != nil; y = y.NextSibling {
				if y.Type == html.TextNode {
					j.Title += y.Data
				}
			}
			j.Title = strings.TrimSpace(j.Title)
		}
		if attr(x, "itemprop") == "description" {
			j.Description = text(x)
			// The portal sometimes places a div inside a paragraph, which HTML parsing moves outside it.
			if j.Description == "" && x.Data == "p" {
				for y := x.NextSibling; y != nil; y = y.NextSibling {
					if y.Type == html.ElementNode {
						if y.Data == "div" || y.Data == "p" {
							for z := y; z != nil; z = z.NextSibling {
								if z.Type != html.ElementNode {
									continue
								}
								if z.Data != "p" && z.Data != "div" && z.Data != "ul" && z.Data != "ol" {
									break
								}
								j.Description += " " + text(z)
							}
							j.Description = strings.TrimSpace(j.Description)
						}
						break
					}
				}
			}
		}
		if x.Data == "dt" {
			for y := x.NextSibling; y != nil; y = y.NextSibling {
				if y.Type != html.ElementNode {
					continue
				}
				if y.Data == "dd" {
					switch strings.ToLower(text(x)) {
					case "location":
						j.Location = text(y)
					case "salary details":
						j.Salary = text(y)
					case "closing date":
						j.Deadline = vacancyDate(text(y))
					case "posted date", "date posted":
						j.Posted = vacancyDate(text(y))
					}
				}
				break
			}
		}
	})
	if j.Title == "" || j.Description == "" {
		return nil
	}
	sum := sha256.Sum256([]byte(council + "|" + raw))
	j.ID = hex.EncodeToString(sum[:12])
	j.Matched = Matches(j.Title + " " + j.Description)
	return []Job{j}
}
