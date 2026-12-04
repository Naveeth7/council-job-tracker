package tracker

import (
	"regexp"
	"strconv"

	"golang.org/x/net/html"
)

var jobDescriptionCountPattern = regexp.MustCompile(`\bsetJobsCount\(\s*['"]?([0-9]+)['"]?\s*\)`)

func jobDescriptionCount(n *html.Node) int {
	total := -1
	walk(n, func(x *html.Node) {
		if x.Data != "script" || x.FirstChild == nil {
			return
		}
		for _, m := range jobDescriptionCountPattern.FindAllStringSubmatch(x.FirstChild.Data, -1) {
			if v, err := strconv.Atoi(m[1]); err == nil && v > total {
				total = v
			}
		}
	})
	return total
}
