package tracker

import "sort"

// Joint recruitment portals expose the same adverts for both councils. Publish
// each advert once, retaining both council names for the dashboard filters.
func sharedPortalJobs(jobs []Job, councils []Council) []Job {
	source := map[string]string{}
	counts := map[string]int{}
	for _, c := range councils {
		if c.URL != "" {
			source[c.Name] = c.URL
			counts[c.URL]++
		}
	}
	seen := map[string]int{}
	out := []Job{}
	for _, j := range jobs {
		portal := source[j.Council]
		if portal == "" || counts[portal] < 2 {
			out = append(out, j)
			continue
		}
		key := portal + "|" + j.URL
		if i, ok := seen[key]; ok {
			exists := false
			for _, n := range out[i].Councils {
				if n == j.Council {
					exists = true
				}
			}
			if !exists {
				out[i].Councils = append(out[i].Councils, j.Council)
			}
			continue
		}
		j.Councils = []string{j.Council}
		seen[key] = len(out)
		out = append(out, j)
	}
	for i := range out {
		if len(out[i].Councils) > 1 {
			sort.Strings(out[i].Councils)
			out[i].Council = out[i].Councils[0]
		}
	}
	return out
}
